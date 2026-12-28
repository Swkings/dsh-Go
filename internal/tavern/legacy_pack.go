package tavern

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

var errPackRecovery = errors.New("tavern/pack-recovery")

// All open pack connections live under Library.mu. Work on a private copy
// so a preview, a later validation failure or a stale confirmation cannot
// write to the live catalog or discard local operations.
func (m *migration) copyPackCatalog() (bool, error) {
	path := filepath.Join(m.root, packDBName)
	// A hot rollback journal must be recovered by SQLite against its own
	// database. Otherwise it could undo the newly published catalog on open.
	for _, suffix := range []string{"-journal", "-wal"} {
		sidecar, err := os.Lstat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !sidecar.Mode().IsRegular() {
			return false, errPackStorage
		}
		if sidecar.Size() != 0 {
			return false, errPackRecovery
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return false, errPackStorage
	}
	h := sha256.New()
	if err := copyPackFile(path, filepath.Join(m.snapshot, packDBName), h); err != nil {
		return false, err
	}
	m.digest += fmt.Sprintf("/%x", h.Sum(nil))
	return true, nil
}

func copyPackFile(path, dst string, digest io.Writer) error {
	in, err := os.Open(path)
	if err != nil {
		return errPackStorage
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errPackStorage
	}
	_, err = io.Copy(io.MultiWriter(out, digest), in)
	if out.Close() != nil || err != nil {
		return errPackStorage
	}
	return nil
}

// Never rename the live catalog out of the way. A process exit between
// two renames would leave the library with no visible database.
func (m *migration) publishPackCatalog(ctx context.Context) error {
	dest := filepath.Join(m.root, packDBName)
	backup := filepath.Join(m.snapshot, "previous.sqlite")
	if len(m.globals) > 0 {
		// Globals are the only remaining write that can require a rollback.
		if err := os.Link(dest, backup); err != nil {
			if err := copyPackFile(dest, backup, io.Discard); err != nil {
				return err
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(m.snapshot, packDBName), dest); err != nil {
		return errPackStorage
	}
	if len(m.globals) > 0 {
		if err := m.publishGlobals(ctx); err != nil {
			return errors.Join(err, os.Rename(backup, dest))
		}
	}
	return nil
}

func (m *migration) stagePacks(ctx context.Context, source *sql.DB) error {
	var objects, tables int
	err := source.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE type='table')
		FROM pragma_table_list WHERE schema='main' AND name IN ('gameplay_packs','gameplay_pack_versions')`).Scan(&objects, &tables)
	if err != nil || objects != tables || tables == 1 {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	if tables == 0 {
		return nil
	}
	rows, err := source.QueryContext(ctx, `SELECT p.installed_pack_id, p.external_pack_id, v.pack_version,
		v.manifest_raw, v.digest, v.original_zip, v.inspection_json, v.availability_revision, v.removed
		FROM gameplay_pack_versions v LEFT JOIN gameplay_packs p ON p.installed_pack_id = v.installed_pack_id
		ORDER BY p.rowid, v.rowid`)
	if err != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	defer rows.Close()
	if !rows.Next() {
		if rows.Err() != nil {
			return cmp.Or(ctx.Err(), errDatabase)
		}
		return nil
	}
	existing, err := m.copyPackCatalog()
	if err != nil {
		return err
	}
	db, err := openPackDB(m.snapshot)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return cmp.Or(ctx.Err(), errPackStorage)
	}
	defer tx.Rollback()
	for {
		added, err := stagePackVersion(tx, rows)
		if err != nil {
			return cmp.Or(ctx.Err(), err)
		}
		if added {
			m.preview.Packs++
		} else {
			m.preview.Skipped++
		}
		if !rows.Next() {
			break
		}
	}
	if rows.Err() != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	// Even a fully reused set of versions can contain new scope bindings.
	// Close the source cursor before reading them on its single connection.
	if err := rows.Close(); err != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	if err := m.stageBindings(ctx, source, tx); err != nil {
		return err
	}
	if m.preview.Packs == 0 && m.preview.Bindings == 0 {
		return nil
	}
	if tx.Commit() != nil {
		return cmp.Or(ctx.Err(), errPackStorage)
	}
	m.replacePackCatalog = existing
	if !existing {
		m.moves = append(m.moves, move{filepath.Join(m.snapshot, packDBName), filepath.Join(m.root, packDBName)})
	}
	return nil
}

func stagePackVersion(tx *sql.Tx, rows *sql.Rows) (bool, error) {
	var installed, external, version, manifest, digest, inspection string
	var archive []byte
	var revision int
	var removed bool
	if rows.Scan(&installed, &external, &version, &manifest, &digest, &archive, &inspection, &revision, &removed) != nil ||
		installed == "" || revision < 1 || !utf8.ValidString(inspection) || !json.Valid([]byte(inspection)) {
		return false, errDatabase
	}
	if _, ok := storyJSON([]byte(inspection)).(storyObject); !ok {
		return false, errDatabase
	}
	pack, err := decodePack(archive)
	if err != nil || pack.digest != digest || pack.manifestRaw != manifest ||
		pack.manifest["packId"] != external || pack.manifest["packVersion"] != version {
		return false, errDatabase
	}
	// Validate the declared resources against the authoritative archive, but
	// keep the historical inspection, including unknown future diagnostics.
	if _, err := inspectPack(pack); err != nil {
		return false, errDatabase
	}
	var local string
	err = tx.QueryRow("SELECT installed_pack_id FROM gameplay_packs WHERE external_pack_id=?", external).Scan(&local)
	if errors.Is(err, sql.ErrNoRows) {
		local = installed
		var taken bool
		if tx.QueryRow("SELECT EXISTS(SELECT 1 FROM gameplay_packs WHERE installed_pack_id=?)", local).Scan(&taken) != nil {
			return false, errPackStorage
		}
		if taken {
			local = legacyID("pack", installed+"\x00"+external)
		}
		if _, err := tx.Exec("INSERT INTO gameplay_packs(installed_pack_id,external_pack_id) VALUES(?,?)", local, external); err != nil {
			return false, errPackStorage
		}
	} else if err != nil {
		return false, errPackStorage
	}
	var saved string
	err = tx.QueryRow("SELECT digest FROM gameplay_pack_versions WHERE installed_pack_id=? AND pack_version=?", local, version).Scan(&saved)
	if err == nil {
		if saved != digest {
			return false, errPackConflict
		}
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, errPackStorage
	}
	_, err = tx.Exec(`INSERT INTO gameplay_pack_versions
		(installed_pack_id,pack_version,manifest_raw,digest,original_zip,inspection_json,availability_revision,removed)
		VALUES(?,?,?,?,?,?,?,?)`, local, version, manifest, digest, archive, inspection, revision, removed)
	if err != nil {
		return false, errPackStorage
	}
	return true, nil
}
