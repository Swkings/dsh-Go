package tavern

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
)

// PackCast records the original adoption. An edited or deleted character
// is never replaced by replaying the same import.
type PackCast struct {
	FromManifest   bool    `json:"fromManifest"`
	Ref            PackRef `json:"ref"`
	LocalCastID    string  `json:"localCastId"`
	DomainID       string  `json:"domainId"`
	OperationID    string  `json:"operationId"`
	CharacterID    string  `json:"characterId"`
	HistoryPending bool    `json:"historyPending"`
}

// Dart uses the authoring ledger for cast imports. Keep its operation IDs
// independent of gameplay_operations, where version removals are recorded.
const packCastSchema = `CREATE TABLE IF NOT EXISTS gameplay_cast_operations (
  domain_id TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  installed_pack_id TEXT NOT NULL,
  pack_version TEXT NOT NULL,
  local_cast_id TEXT NOT NULL,
  character_id TEXT NOT NULL UNIQUE,
  published INTEGER NOT NULL,
  from_manifest INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (domain_id, operation_id),
  FOREIGN KEY (installed_pack_id, pack_version)
    REFERENCES gameplay_pack_versions(installed_pack_id, pack_version)
)`

type packCastQuery interface {
	QueryRow(string, ...any) *sql.Row
}

// A binding lookup must use its own transaction, even when the catalog has
// never imported a character. Older catalogs only have resource receipts.
func lookupBindingCast(q packCastQuery, ref PackCastRef) (*PackCast, bool, error) {
	var exists, hasSource bool
	if q.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='gameplay_cast_operations'),
		EXISTS(SELECT 1 FROM pragma_table_info('gameplay_cast_operations') WHERE name='from_manifest')`).Scan(&exists, &hasSource) != nil {
		return nil, false, errPackStorage
	}
	if !exists {
		return nil, false, nil
	}
	column := "from_manifest"
	if !hasSource {
		column = "0"
	}
	cast := PackCast{DomainID: ref.DomainID, OperationID: ref.OperationID}
	var published bool
	err := q.QueryRow(`SELECT installed_pack_id, pack_version, local_cast_id, character_id, published, `+column+`
		FROM gameplay_cast_operations WHERE domain_id = ? AND operation_id = ?`, ref.DomainID, ref.OperationID).
		Scan(&cast.Ref.InstalledPackID, &cast.Ref.PackVersion, &cast.LocalCastID, &cast.CharacterID, &published, &cast.FromManifest)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, errPackStorage
	}
	return &cast, published, nil
}

func (s packStore) castOperation(domainID, operationID string, write bool) (*PackCast, bool, error) {
	if write {
		var hasSource bool
		if s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('gameplay_cast_operations') WHERE name='from_manifest')").Scan(&hasSource) != nil {
			return nil, false, errPackStorage
		}
		if !hasSource {
			if _, err := s.db.Exec("ALTER TABLE gameplay_cast_operations ADD COLUMN from_manifest INTEGER NOT NULL DEFAULT 0"); err != nil {
				return nil, false, errPackStorage
			}
		}
	}
	cast, published, err := lookupBindingCast(s.db, PackCastRef{domainID, operationID})
	if cast != nil && !idPattern.MatchString(cast.CharacterID) {
		return nil, false, errPackStorage
	}
	return cast, published, err
}

// ReadPackCast only returns confirmed mappings. It never publishes a prepared import.
func (l *Library) ReadPackCast(domainID, operationID string) (*PackCast, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s, err := l.packCatalog(false)
	if errors.Is(err, errPackMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer s.db.Close()
	cast, published, err := s.castOperation(domainID, operationID, false)
	if !published {
		return nil, err
	}
	return cast, nil
}

// ImportPackCast explicitly selects one castCard, including from a removed
// version. A manifest cast member with the same local ID is a different source.
func (l *Library) ImportPackCast(ref PackRef, localCastID, domainID, operationID string) (PackCast, error) {
	return l.importPackCast(ref, localCastID, domainID, operationID, false)
}

func (l *Library) ImportPackMember(ref PackRef, localCastID, domainID, operationID string) (PackCast, error) {
	return l.importPackCast(ref, localCastID, domainID, operationID, true)
}

func (l *Library) importPackCast(ref PackRef, localCastID, domainID, operationID string, fromManifest bool) (PackCast, error) {
	if ref.InstalledPackID == "" || ref.PackVersion == "" || localCastID == "" || domainID == "" || operationID == "" {
		return PackCast{}, errPackInvalid
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	s, err := l.packCatalog(false)
	if err != nil {
		return PackCast{}, err
	}
	defer s.db.Close()
	if _, err := s.db.Exec(packCastSchema); err != nil {
		return PackCast{}, errPackStorage
	}
	cast, published, err := s.castOperation(domainID, operationID, true)
	if err != nil {
		return PackCast{}, err
	}
	if cast != nil && (cast.Ref != ref || cast.LocalCastID != localCastID || cast.FromManifest != fromManifest) {
		return PackCast{}, errPackOperation
	}
	if published {
		return *cast, nil
	}
	var domain string
	if s.db.QueryRow(packDomainSQL).Scan(&domain) != nil {
		return PackCast{}, errPackStorage
	}
	if domain != domainID {
		return PackCast{}, errPackRevision
	}
	raw, err := s.castCard(ref, localCastID, fromManifest)
	if err != nil {
		return PackCast{}, err
	}
	root, err := l.root()
	if err != nil {
		return PackCast{}, err
	}
	if cast == nil {
		cast = &PackCast{FromManifest: fromManifest, Ref: ref, LocalCastID: localCastID, DomainID: domainID, OperationID: operationID, CharacterID: rand.Text()}
		if err := s.prepareCast(root, *cast, raw); err != nil {
			return PackCast{}, err
		}
	}
	if err := s.publishCast(root, cast, raw); err != nil {
		return PackCast{}, err
	}
	return *cast, nil
}

func (s packStore) castCard(ref PackRef, localID string, fromManifest bool) ([]byte, error) {
	original, err := s.archive(ref)
	if err != nil {
		return nil, err
	}
	pack, err := decodePack(original)
	if err != nil {
		return nil, errPackStorage
	}
	var raw []byte
	if fromManifest {
		raw, err = packMemberCard(pack.manifest, localID)
		if err != nil {
			return nil, err
		}
	} else {
		for _, row := range packRows(pack.manifest["resources"]) {
			if row["localId"] == localID && row["kind"] == "castCard" {
				raw = pack.files[row["path"].(string)]
				break
			}
		}
		if raw == nil {
			return nil, errPackMissing
		}
	}
	if _, err := decodeCard("", raw); err != nil {
		return nil, errPackInvalid
	}
	return raw, nil
}

func (s packStore) prepareCast(root string, cast PackCast, raw []byte) error {
	stage := filepath.Join(root, ".pack-cast-"+cast.CharacterID)
	if os.Mkdir(stage, 0700) != nil {
		return errPackStorage
	}
	err := os.WriteFile(filepath.Join(stage, "card"), raw, 0600)
	if err == nil {
		_, err = s.db.Exec(`INSERT INTO gameplay_cast_operations
			(domain_id, operation_id, installed_pack_id, pack_version, local_cast_id, character_id, published, from_manifest)
			VALUES(?, ?, ?, ?, ?, ?, 0, ?)`, cast.DomainID, cast.OperationID, cast.Ref.InstalledPackID,
			cast.Ref.PackVersion, cast.LocalCastID, cast.CharacterID, cast.FromManifest)
	}
	if err != nil {
		os.RemoveAll(stage)
		return errPackStorage
	}
	return nil
}

func (s packStore) publishCast(root string, cast *PackCast, raw []byte) error {
	// A restart can land on either side of the directory rename. Only adopt the
	// prepared original, never overwrite a destination or restore a deleted card.
	stage := filepath.Join(root, ".pack-cast-"+cast.CharacterID)
	target := filepath.Join(root, cast.CharacterID)
	dir := stage
	if _, err := os.Lstat(stage); errors.Is(err, os.ErrNotExist) {
		dir = target
	} else if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
		return errPackStorage
	}
	if shelfCard(dir) != nil {
		return errPackStorage
	}
	if saved, err := os.ReadFile(filepath.Join(dir, "card")); err != nil || !bytes.Equal(saved, raw) {
		return errPackStorage
	}
	if dir == stage {
		// A staged card.json would override the selected envelope on the shelf.
		if entries, err := os.ReadDir(stage); err != nil || len(entries) != 1 || os.Rename(stage, target) != nil {
			return errPackStorage
		}
	}
	// The character is already visible. Report that adoption even if its
	// history marker must be completed by replaying the same operation.
	_, err := s.db.Exec(`UPDATE gameplay_cast_operations SET published = 1
		WHERE domain_id = ? AND operation_id = ?`, cast.DomainID, cast.OperationID)
	cast.HistoryPending = err != nil
	return nil
}
