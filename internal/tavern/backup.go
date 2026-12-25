package tavern

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const legacyDB = "tavern.sqlite3"

var errBackup = errors.New("tavern/invalid-backup")

type legacyManifest struct {
	Format            string
	Version           int
	CreatedAt         string
	SQLiteUserVersion int
	Directories       []string
	Files             []struct {
		Path   string
		Size   *int64
		SHA256 string
	}
}

func safeName(path string) bool {
	return path != "." && fs.ValidPath(path) && !strings.ContainsAny(path, "\\:\x00") && filepath.IsLocal(path)
}

// Settings may contain private provider configuration. Only data understood
// by the new library is copied, and nothing in a backup can request an
// absolute path, a plugin load or a network fetch.
func wanted(path string) bool {
	if path == legacyDB || strings.HasPrefix(path, "lorebooks/") && strings.HasSuffix(path, ".json") {
		return true
	}
	parts := strings.SplitN(path, "/", 3)
	if len(parts) != 3 || parts[0] != "characters" || strings.HasPrefix(parts[1], ".") {
		return false
	}
	file := parts[2]
	return file == "card.json" || file == "library.json" || file == "source.png" || file == "portrait.png" || file == "original.json" || file == "original.png" || file == "original.charx" ||
		strings.HasPrefix(file, "avatar") && strings.HasSuffix(file, ".png") || strings.HasPrefix(file, "resources/")
}

func excludedArtifact(name string) bool {
	switch name {
	case "settings.json.writing", "regex-library.json.writing", "personas/index.json.writing", "character-index", legacyDB + "-wal", legacyDB + "-journal", legacyDB + "-shm":
		return true
	}
	parts := strings.SplitN(name, "/", 3)
	switch parts[0] {
	case "character-index":
		return true
	case "characters":
		return len(parts) > 1 && (strings.HasPrefix(parts[1], ".staging-") || strings.HasPrefix(parts[1], ".trash-")) || len(parts) == 3 && (parts[2] == "card.json.writing" || parts[2] == "import-report.json.writing")
	case "lorebooks":
		return len(parts) == 2 && strings.HasSuffix(parts[1], ".json.writing")
	}
	return false
}

func snapshotFile(dst, name string, src io.Reader, size int64, check string) error {
	digest := sha256.New()
	var out io.Writer = digest
	var file *os.File
	var settings bytes.Buffer
	if name == "settings.json" || name == personaIndex || name == regexLibraryFile {
		out = io.MultiWriter(&settings, digest)
	} else if wanted(name) {
		path := filepath.Join(dst, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		var err error
		file, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		out = io.MultiWriter(file, digest)
	}
	count, err := io.Copy(out, src)
	if file != nil {
		err = errors.Join(err, file.Close())
	}
	if err != nil || count != size || check != "" && hex.EncodeToString(digest.Sum(nil)) != check {
		return errBackup
	}
	if name == "settings.json" {
		return snapshotWorldDefaults(dst, settings.Bytes())
	}
	if name == personaIndex {
		return snapshotProfiles(dst, settings.Bytes())
	}
	if name == regexLibraryFile {
		return snapshotRegexLibrary(dst, settings.Bytes())
	}
	return nil
}

// Fulfil the same manifest contract as io/tavern_backup.dart, including
// hashes for unneeded files. A damaged backup must not appear importable.
func unpackBackup(ctx context.Context, path, dst string) (int, error) {
	zipFile, err := zip.OpenReader(path)
	if err != nil {
		return 0, errBackup
	}
	defer zipFile.Close()
	entries := make(map[string]*zip.File)
	for _, entry := range zipFile.File {
		name := strings.TrimSuffix(entry.Name, "/")
		key := strings.ToLower(name)
		if !safeName(name) || entries[key] != nil || entry.Mode()&fs.ModeSymlink != 0 ||
			!entry.Mode().IsRegular() && !entry.FileInfo().IsDir() {
			return 0, errBackup
		}
		entries[key] = entry
	}
	take := func(name string, dir bool) *zip.File {
		key := strings.ToLower(name)
		entry := entries[key]
		if entry == nil || strings.TrimSuffix(entry.Name, "/") != name || entry.FileInfo().IsDir() != dir {
			return nil
		}
		delete(entries, key)
		return entry
	}
	entry := take("manifest.json", false)
	if entry == nil || take("data", true) == nil {
		return 0, errBackup
	}
	file, err := entry.Open()
	if err != nil {
		return 0, errBackup
	}
	var manifest legacyManifest
	raw, err := io.ReadAll(file)
	file.Close()
	if err != nil || !utf8.Valid(raw) || json.Unmarshal(raw, &manifest) != nil || manifest.Format != "dshgo-tavern-backup" ||
		manifest.Version != 1 || manifest.SQLiteUserVersion < 1 || manifest.Directories == nil || manifest.Files == nil {
		return 0, errBackup
	}
	if _, err := time.Parse(time.RFC3339Nano, manifest.CreatedAt); err != nil {
		return 0, errBackup
	}
	declared := map[string]bool{".": true}
	for _, dir := range manifest.Directories {
		if !safeName(dir) || excludedArtifact(dir) || take("data/"+dir, true) == nil {
			return 0, errBackup
		}
		declared[dir] = true
	}
	hasDB := false
	for _, item := range manifest.Files {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		name := item.Path
		entry := take("data/"+name, false)
		if entry == nil || !safeName(name) || !declared[filepath.ToSlash(filepath.Dir(name))] ||
			excludedArtifact(name) || item.Size == nil || *item.Size < 0 ||
			uint64(*item.Size) != entry.UncompressedSize64 || len(item.SHA256) != 64 {
			return 0, errBackup
		}
		if name == legacyDB {
			hasDB = true
		}
		src, err := entry.Open()
		if err != nil {
			return 0, errBackup
		}
		err = snapshotFile(dst, name, src, *item.Size, item.SHA256)
		src.Close()
		if err != nil {
			return 0, err
		}
	}
	if !hasDB || len(entries) != 0 {
		return 0, errBackup
	}
	return manifest.SQLiteUserVersion, nil
}

func copyLegacy(ctx context.Context, path, dst string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	// Do not open SQLite against the user's directory, even in read-only
	// mode. An active WAL can be newer than the main database.
	for _, suffix := range []string{"-wal", "-journal"} {
		if file, err := root.Lstat(legacyDB + suffix); err == nil && file.Size() != 0 {
			return errors.New("tavern/close-old-client-or-export-backup")
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if !safeName(name) || entry.Type()&fs.ModeSymlink != 0 {
			return errBackup
		}
		if entry.IsDir() {
			if !strings.Contains(name, "/") && name != "characters" && name != "lorebooks" && name != "personas" {
				return fs.SkipDir
			}
			return nil
		}
		if !wanted(name) && name != "settings.json" && name != personaIndex && name != regexLibraryFile {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return errBackup
		}
		src, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		defer src.Close()
		return snapshotFile(dst, name, src, info.Size(), "")
	})
}

// The preview retains no history or credentials. Confirming requires the
// same detached, validated snapshot, even when the source is a directory.
func snapshotDigest(dir string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		defer file.Close()
		hash := sha256.New()
		if _, err = io.Copy(hash, file); err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%x\n", strings.TrimPrefix(path, dir), hash.Sum(nil))
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}
