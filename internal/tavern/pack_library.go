package tavern

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// Library.mu protects each connection's lifetime, including against a
// migration replacing the catalog. Browsing an empty library creates no files.
func (l *Library) packCatalog(create bool) (packStore, error) {
	root, err := l.root()
	if err != nil {
		return packStore{}, err
	}
	if !create {
		if _, err := os.Lstat(filepath.Join(root, packDBName)); errors.Is(err, os.ErrNotExist) {
			return packStore{}, errPackMissing
		}
	}
	db, err := openPackDB(root)
	return packStore{db}, err
}

func (l *Library) Packs(includeRemoved bool) ([]PackVersion, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	store, err := l.packCatalog(false)
	if errors.Is(err, errPackMissing) {
		return []PackVersion{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer store.db.Close()
	versions, err := store.list(includeRemoved)
	if err != nil {
		return nil, err
	}
	for i := range versions {
		versions[i].describe()
	}
	return versions, nil
}

func (l *Library) ImportPack(ctx context.Context, raw []byte) (PackImport, error) {
	pack, err := decodePack(raw)
	if err != nil {
		return PackImport{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return PackImport{}, err
	}
	store, err := l.packCatalog(true)
	if err != nil {
		return PackImport{}, err
	}
	defer store.db.Close()
	saved, err := store.lookup(pack.manifest["packId"].(string), pack.manifest["packVersion"].(string))
	if err != nil {
		return PackImport{}, err
	}
	if saved != nil {
		if saved.Digest != pack.digest {
			return PackImport{}, errPackConflict
		}
		saved.describe()
		return PackImport{Version: *saved, Reused: true}, nil
	}
	inspection, err := inspectPack(pack)
	if err != nil {
		return PackImport{}, err
	}
	if err := ctx.Err(); err != nil {
		return PackImport{}, err
	}
	result, err := store.insert(pack, inspection)
	if err != nil {
		return PackImport{}, err
	}
	result.Version.describe()
	return result, nil
}

func (l *Library) ExportPack(ref PackRef) ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	store, err := l.packCatalog(false)
	if err != nil {
		return nil, err
	}
	defer store.db.Close()
	return store.archive(ref)
}

func (l *Library) PackResource(ref PackRef, localID string) ([]byte, string, error) {
	raw, err := l.ExportPack(ref)
	if err != nil {
		return nil, "", err
	}
	pack, err := decodePack(raw)
	if err != nil {
		return nil, "", errPackStorage
	}
	for _, resource := range packRows(pack.manifest["resources"]) {
		if resource["localId"] != localID {
			continue
		}
		ext := "bin"
		switch resource["kind"] {
		case "lorebook", "regex", "castCard":
			ext = "json"
		}
		return pack.files[resource["path"].(string)], ext, nil
	}
	return nil, "", errPackMissing
}

func (l *Library) RemovePack(ref PackRef, expected PackRevision, operationID string) (PackRemoval, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	store, err := l.packCatalog(false)
	if err != nil {
		return PackRemoval{}, err
	}
	defer store.db.Close()
	return store.remove(ref, expected, operationID)
}
