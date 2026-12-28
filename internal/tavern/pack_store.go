package tavern

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/ncruces/go-sqlite3/driver"
)

const packDBName = "gameplay.sqlite"

// Keep the Dart catalog and receipt layout. Resource bytes live in original_zip.
const packSchema = `
CREATE TABLE authoring_domain (
  singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
  domain_id TEXT NOT NULL
);
CREATE TABLE gameplay_packs (
  installed_pack_id TEXT NOT NULL PRIMARY KEY,
  external_pack_id TEXT NOT NULL UNIQUE
);
CREATE TABLE gameplay_pack_versions (
  installed_pack_id TEXT NOT NULL,
  pack_version TEXT NOT NULL,
  manifest_raw TEXT NOT NULL,
  digest TEXT NOT NULL,
  original_zip BLOB NOT NULL,
  inspection_json TEXT NOT NULL,
  availability_revision INTEGER NOT NULL,
  removed INTEGER NOT NULL,
  PRIMARY KEY (installed_pack_id, pack_version),
  FOREIGN KEY (installed_pack_id) REFERENCES gameplay_packs(installed_pack_id)
);
CREATE TABLE gameplay_operations (
  domain_id TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  request_json TEXT NOT NULL,
  result_json TEXT NOT NULL,
  PRIMARY KEY (domain_id, operation_id)
);`

type packStore struct{ db *sql.DB }

// SQLite decodes the filename before passing it to the Go VFS. A file:///
// URL would turn a Windows drive path like C:/data into /C:/data.
func sqliteFileURI(path, query string) string {
	return "file:" + url.PathEscape(filepath.ToSlash(path)) + "?" + query
}

func openPackDB(root string) (*sql.DB, error) {
	if root == "" {
		return nil, errPackStorage
	}
	path, err := filepath.Abs(filepath.Join(root, packDBName))
	if err != nil {
		return nil, errPackStorage
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		if os.MkdirAll(root, 0700) != nil {
			return nil, errPackStorage
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil || file.Close() != nil {
			return nil, errPackStorage
		}
	} else if err != nil || !info.Mode().IsRegular() {
		return nil, errPackStorage
	}
	uri := sqliteFileURI(path, "mode=rw&_pragma=foreign_keys(1)&_pragma=trusted_schema(0)")
	db, err := sql.Open("sqlite3", uri)
	if err != nil {
		return nil, errPackStorage
	}
	db.SetMaxOpenConns(1)
	if info == nil || info.Size() == 0 {
		err = initPackDB(db)
	} else {
		// A damaged catalog must not silently acquire a new revision domain.
		var domain string
		err = db.QueryRow(packDomainSQL).Scan(&domain)
	}
	if err != nil {
		db.Close()
		return nil, errPackStorage
	}
	return db, nil
}

func initPackDB(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(packSchema); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO authoring_domain(singleton, domain_id) VALUES(1, ?)", rand.Text()); err != nil {
		return err
	}
	return tx.Commit()
}

const packDomainSQL = "SELECT domain_id FROM authoring_domain WHERE singleton = 1"

const packVersionSQL = `
SELECT p.installed_pack_id, p.external_pack_id, v.pack_version,
       v.manifest_raw, v.digest, v.inspection_json, d.domain_id, v.availability_revision, v.removed
FROM gameplay_packs p JOIN gameplay_pack_versions v ON v.installed_pack_id = p.installed_pack_id
CROSS JOIN authoring_domain d WHERE d.singleton = 1`

const lookupPackSQL = packVersionSQL + " AND p.external_pack_id = ? AND v.pack_version = ?"

func scanPackVersion(row interface{ Scan(...any) error }) (PackVersion, error) {
	var v PackVersion
	var inspection []byte
	if err := row.Scan(&v.Ref.InstalledPackID, &v.ExternalPackID, &v.Ref.PackVersion,
		&v.ManifestRaw, &v.Digest, &inspection, &v.Availability.DomainID, &v.Availability.Revision, &v.Removed); err != nil {
		return PackVersion{}, err
	}
	raw := []byte(strings.TrimPrefix(v.ManifestRaw, "\ufeff"))
	if !json.Valid(raw) || !json.Valid(inspection) {
		return PackVersion{}, errPackStorage
	}
	v.Manifest, _ = storyJSON(raw).(storyObject)
	v.Inspection, _ = storyJSON(inspection).(storyObject)
	if v.Manifest == nil || v.Inspection == nil {
		return PackVersion{}, errPackStorage
	}
	return v, nil
}

func (s packStore) list(includeRemoved bool) ([]PackVersion, error) {
	rows, err := s.db.Query(packVersionSQL+" AND (v.removed = 0 OR ?) ORDER BY p.rowid, v.rowid", includeRemoved)
	if err != nil {
		return nil, errPackStorage
	}
	defer rows.Close()
	versions := []PackVersion{}
	for rows.Next() {
		v, err := scanPackVersion(rows)
		if err != nil {
			return nil, errPackStorage
		}
		versions = append(versions, v)
	}
	if rows.Err() != nil {
		return nil, errPackStorage
	}
	return versions, nil
}

func (s packStore) lookup(externalID, version string) (*PackVersion, error) {
	v, err := scanPackVersion(s.db.QueryRow(lookupPackSQL, externalID, version))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errPackStorage
	}
	return &v, nil
}

func (s packStore) insert(pack decodedPack, inspection storyObject) (PackImport, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return PackImport{}, errPackStorage
	}
	defer tx.Rollback()
	external, version := pack.manifest["packId"], pack.manifest["packVersion"]
	saved, err := scanPackVersion(tx.QueryRow(lookupPackSQL, external, version))
	if err == nil {
		if saved.Digest != pack.digest {
			return PackImport{}, errPackConflict
		}
		// A repacked ZIP can have the same digest. Keep the original bytes,
		// diagnostics and availability, including an existing tombstone.
		return PackImport{Version: saved, Reused: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return PackImport{}, errPackStorage
	}
	diagnostics, err := directJSON(inspection)
	if err != nil {
		return PackImport{}, errPackStorage
	}
	if _, err := tx.Exec(`INSERT INTO gameplay_packs(installed_pack_id, external_pack_id)
		VALUES(?, ?) ON CONFLICT(external_pack_id) DO NOTHING`, rand.Text(), external); err != nil {
		return PackImport{}, errPackStorage
	}
	if _, err := tx.Exec(`INSERT INTO gameplay_pack_versions
		(installed_pack_id, pack_version, manifest_raw, digest, original_zip, inspection_json, availability_revision, removed)
		SELECT installed_pack_id, ?, ?, ?, ?, ?, 1, 0 FROM gameplay_packs WHERE external_pack_id = ?`,
		version, pack.manifestRaw, pack.digest, pack.archive, diagnostics, external); err != nil {
		return PackImport{}, errPackStorage
	}
	saved, err = scanPackVersion(tx.QueryRow(lookupPackSQL, external, version))
	if err != nil || tx.Commit() != nil {
		return PackImport{}, errPackStorage
	}
	return PackImport{Version: saved}, nil
}

func (s packStore) archive(ref PackRef) ([]byte, error) {
	var raw []byte
	err := s.db.QueryRow(`SELECT original_zip FROM gameplay_pack_versions
		WHERE installed_pack_id = ? AND pack_version = ?`, ref.InstalledPackID, ref.PackVersion).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errPackMissing
	}
	if err != nil {
		return nil, errPackStorage
	}
	return raw, nil
}
