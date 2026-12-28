package tavern

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type PackDraftAsset struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Format string `json:"format"`
	Size   int    `json:"size"`
}

type draftAsset struct {
	PackDraftAsset
	path string
	data []byte
}

var errPackDraftMedia = errors.New("tavern/pack-draft-media")

func (l *Library) PackDraftMedia(cardID, draftID string, revision int) ([]PackDraftAsset, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, err := l.directory(cardID)
	if err != nil {
		return nil, err
	}
	if draftID != "" || revision != 0 {
		draft, err := readAuthorDraft(dir, cardID, draftID)
		if err != nil || draft.Revision != revision {
			return nil, errPackDraftStale
		}
	}
	media, err := draftMedia(dir, draftID, nil)
	if err != nil {
		return nil, err
	}
	out := make([]PackDraftAsset, len(media))
	for i, asset := range media {
		out[i] = asset.PackDraftAsset
	}
	return out, nil
}

func embeddedDraftPath(uri string) string {
	for _, prefix := range []string{"embeded://", "embedded://", "__asset:"} {
		if path, ok := strings.CutPrefix(uri, prefix); ok && packPath(path) {
			return path
		}
	}
	return ""
}

func draftAssetRows(raw []byte) []storyObject {
	doc := authorObject(string(raw))
	data, _ := doc["data"].(storyObject)
	return packRows(data["assets"])
}

// Only bytes from the retained CHARX may enter an export. Legacy CHARX
// imports also have an extracted copy. Compare it with the original, never
// use it as a substitute when the original is missing or differs.
func matchesDraftResource(root *os.Root, path string, data []byte) bool {
	if !safeName(path) {
		return false
	}
	name := "resources"
	for _, part := range strings.Split(path, "/") {
		if info, err := root.Lstat(name); err != nil || !info.IsDir() {
			return false
		}
		name = filepath.Join(name, part)
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
		return false
	}
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, io.LimitReader(f, int64(len(data))+1))
	sum := sha256.Sum256(data)
	return err == nil && bytes.Equal(sum[:], h.Sum(nil))
}

func draftMedia(dir, draftID string, ids []string) ([]draftAsset, error) {
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	items, err := readDraftMedia(dir, draftID, selected)
	if err == nil && len(ids) != 0 && len(items) != len(ids) {
		return nil, errPackDraftMedia
	}
	return items, err
}

func mediaFile(root *os.Root, name string) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errPackDraftMedia
	}
	return root.ReadFile(name)
}

func readDraftMedia(dir, draftID string, selected map[string]bool) ([]draftAsset, error) {
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, errPackDraftMedia
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errPackDraftMedia
	}
	defer root.Close()
	var proof []byte
	if draftID != "" {
		proof, err = mediaFile(root, draftID+".media")
		if err != nil || len(proof) != sha256.Size {
			return nil, nil
		}
	}
	raw, err := mediaFile(root, "card")
	if err != nil {
		return nil, errPackDraftMedia
	}
	if format(raw) != "charx" {
		return nil, nil
	}
	files, err := draftMediaFiles(raw)
	if err != nil {
		return nil, err
	}
	f := files["card.json"]
	if f == nil || !f.Mode().IsRegular() {
		return nil, errPackDraftMedia
	}
	original, err := readPackFile(f)
	if err != nil {
		return nil, errPackDraftMedia
	}
	current, err := mediaFile(root, "card.json")
	if errors.Is(err, os.ErrNotExist) && draftID == "" {
		current = original
	} else if err != nil {
		return nil, errPackDraftMedia
	}
	identity, err := mediaFile(root, "library.json")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, errPackDraftMedia
	}
	hash := mediaProof(draftID, sha256.Sum256(current), sha256.Sum256(identity), sha256.Sum256(raw))
	if draftID != "" && !bytes.Equal(proof, hash[:]) {
		return nil, nil
	}
	known := map[string]bool{}
	if identity != nil {
		meta := authorObject(string(identity))
		paths, ok := stateNames(meta["resources"])
		if !ok || meta["sourceFormat"] != "charx" {
			return nil, nil
		}
		for _, path := range paths {
			known[path] = true
		}
	}
	// An edit to data.assets cannot expose an undeclared archive member.
	declared := map[string]bool{}
	for _, row := range draftAssetRows(original) {
		uri, _ := row["uri"].(string)
		if path := embeddedDraftPath(uri); path != "" && path != "card.json" {
			declared[path] = true
		}
	}
	var result []draftAsset
	for _, row := range draftAssetRows(current) {
		uri, _ := row["uri"].(string)
		path := embeddedDraftPath(uri)
		f := files[path]
		if !declared[path] || f == nil || !f.Mode().IsRegular() || identity != nil && !known[path] {
			continue
		}
		delete(declared, path)
		id := legacyID("draft-asset:"+filepath.Base(dir)+":"+string(hash[:]), path)
		if len(selected) > 0 && !selected[id] {
			continue
		}
		data, err := readPackFile(f)
		if err != nil || identity != nil && !matchesDraftResource(root, path, data) {
			continue
		}
		format := plainDraftImage(data)
		if format == "" {
			continue
		}
		kind, _ := row["type"].(string)
		switch kind {
		case "icon", "background", "emotion":
		default:
			kind = "other"
		}
		item := PackDraftAsset{ID: id, Kind: kind, Format: format, Size: len(data)}
		if len(selected) == 0 {
			data = nil
		}
		result = append(result, draftAsset{item, path, data})
	}
	return result, nil
}

func draftMediaFiles(raw []byte) (map[string]*zip.File, error) {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, errPackDraftMedia
	}
	if len(z.File) > packMaxEntries {
		return nil, errPackLimit
	}
	files := map[string]*zip.File{}
	remaining := uint64(packMaxBytes)
	for _, f := range z.File {
		if f.UncompressedSize64 > remaining {
			return nil, errPackLimit
		}
		remaining -= f.UncompressedSize64
		if f.Flags&1 != 0 || f.ExternalAttrs>>16&0xf000 == 0xa000 || packEntryName(f) != f.Name ||
			!packPath(strings.TrimSuffix(f.Name, "/")) || files[f.Name] != nil {
			return nil, errPackDraftMedia
		}
		files[f.Name] = f
	}
	return files, nil
}
