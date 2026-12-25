package live2d

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPackModelIntegrity(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name string
		file int
		body string
		want error
	}{
		{"selected-model", 5, `{"model":"other.model3.json"}`, errModel},
		{"invalid-model", 0, "{}", errModel},
		{"invalid-version", 0, strings.Replace(fixtureModel, ":3", ":2", 1), errModel},
		{"duplicate-names", 0, strings.Replace(fixtureModel, `"Version":3`, `"Version":3,"Versi\u006fn":3`, 1), errModel},
		{"reference-parent", 0, strings.Replace(fixtureModel, "m.moc3", "../m.moc3", 1), errModel},
		{"external", 0, strings.Replace(fixtureModel, "m.moc3", "https://example.invalid/m.moc3", 1), errModel},
		{"query", 0, strings.Replace(fixtureModel, "m.moc3", "m.moc3?file", 1), errModel},
		{"escaped", 0, strings.Replace(fixtureModel, "m.moc3", "%2e%2e/m.moc3", 1), errModel},
		{"missing-sound", 0, strings.Replace(fixtureModel, `"idle.motion3.json"`, `"idle.motion3.json","Sound":"missing.wav"`, 1), errModel},
		{"missing-motion", 0, strings.Replace(fixtureModel, "idle.motion3.json", "unknown.json", 1), errModel},
		{"expressions", 0, strings.Replace(fixtureModel, `"Name":"wave"`, `"Name":1`, 1), errModel},
		{"bad-moc", 1, "MOC2\x01", errModel},
		{"low-version", 1, "MOC3\x00", errMoc},
		{"high-version", 1, "MOC3\x07", errMoc},
		{"empty-texture", 2, "", errModel},
		{"invalid-json", 3, "[]", errModel},
		{"depth", 4, strings.Repeat(`{"a":`, 65) + `null` + strings.Repeat("}", 65), errModel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := completePack()
			entries[tc.file].data = tc.body
			if _, err := install(t.Context(), root, writeZIP(t, entries), root, fixturePin); err != tc.want {
				t.Fatalf("got %v; want %v", err, tc.want)
			}
			if info, err := Inspect(root); info != nil || err != nil {
				t.Fatal("rejected model persisted")
			}
		})
	}
}

func TestPackDamagedAndLinkedFiles(t *testing.T) {
	root := t.TempDir()
	fixtureInstall(t, root, root, completePack())
	dir := filepath.Join(root, "pack")
	if err := os.RemoveAll(filepath.Join(dir, "runtime")); err != nil {
		t.Fatal(err)
	}
	damaged, err := Inspect(root)
	if err != nil || damaged == nil || damaged.Problem != errNoRuntime.Error() || damaged.Revision == "" || damaged.Name != "" {
		t.Fatal("no safe damaged pack status")
	}
	again, err := Inspect(root)
	if err != nil || *again != *damaged {
		t.Fatal("unstable damaged identity")
	}
	if _, _, err := Open(root); err != errNoRuntime {
		t.Fatal("damaged package opened")
	}
	path := filepath.Join(dir, "character/character.json")
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	other, err := Inspect(root)
	if err != nil || other.Revision == damaged.Revision {
		t.Fatal("damaged package change missed")
	}
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	if info, err := Inspect(root); err != nil || info != nil {
		t.Fatal("damaged package not removed")
	}

	target := t.TempDir()
	fixtureInstall(t, target, target, completePack())
	original := filepath.Join(target, "pack")
	if err := os.Symlink(original, dir); err != nil {
		t.Skip("symlinks not supported")
	}
	if _, err := Inspect(root); err != errUnsafe {
		t.Fatal("linked pack offered for replacement")
	}
	if _, err := openPack(root, fixturePin); err != errUnsafe {
		t.Fatal("linked pack opened")
	}
	if err := Remove(root); err != errUnsafe {
		t.Fatal("linked pack removed")
	}
	if _, err := install(t.Context(), root, writeZIP(t, completePack()), root, fixturePin); err != errUnsafe {
		t.Fatal("linked pack overwritten")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	fixtureInstall(t, root, root, completePack())
	link := filepath.Join(dir, "character/account.txt")
	if err := os.Symlink(filepath.Join(original, fixtureCore), link); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(root); err != errUnsafe {
		t.Fatalf("linked file became removable: %v", err)
	}
	if _, err := openPack(root, fixturePin); err != errForbidden {
		t.Fatalf("linked file accepted: %v", err)
	}
	if err := Remove(root); err != errUnsafe {
		t.Fatal("linked file removed")
	}
	if _, err := install(t.Context(), root, writeZIP(t, completePack()), root, fixturePin); err != errUnsafe {
		t.Fatal("linked file overwritten")
	}
	if _, err := os.Readlink(link); err != nil {
		t.Fatal("link changed")
	}
}

func TestPackUnreadable(t *testing.T) {
	root := t.TempDir()
	fixtureInstall(t, root, root, completePack())
	path := filepath.Join(root, "pack/character/m.moc3")
	if err := os.Chmod(path, 0); err != nil {
		t.Skip("file permissions not supported")
	}
	defer os.Chmod(path, 0600)
	if f, err := os.Open(path); err == nil {
		f.Close()
		t.Skip("process can read file despite permissions")
	}
	if _, err := Inspect(root); err != errStorage {
		t.Fatalf("unreadable file offered for removal: %v", err)
	}
	if err := Remove(root); err != errStorage {
		t.Fatal("unreadable file removed")
	}
	if _, err := install(t.Context(), root, writeZIP(t, completePack()), root, fixturePin); err != errStorage {
		t.Fatal("unreadable file overwritten")
	}
	if stat, err := os.Stat(path); err != nil || stat.Mode().Perm() != 0 {
		t.Fatal("unreadable file changed")
	}
}

func TestPackArchiveLimits(t *testing.T) {
	files := func(name string, n uint64) *zip.File {
		return &zip.File{FileHeader: zip.FileHeader{Name: name, UncompressedSize64: n}}
	}
	r := &zip.Reader{File: []*zip.File{files("character/m.model3.json", 1), files("character/m.moc3", MaxPackBytes)}}
	if _, err := targets(r); err != errTooLarge {
		t.Fatal("oversized archive accepted")
	}
	r.File = []*zip.File{files("character/m.model3.json", ^uint64(0))}
	if _, err := targets(r); err != errTooLarge {
		t.Fatal("wrapped archive size")
	}
	r.File = nil
	for i := 0; i <= maxPackFiles; i++ {
		r.File = append(r.File, files("character/m.model3.json", 1))
	}
	if _, err := targets(r); err != errTooLarge {
		t.Fatal("too many members accepted")
	}
	for _, size := range []int64{2, 4} {
		if err := copyExact(t.Context(), io.Discard, bytes.NewReader([]byte("abc")), size, errNotPack); err != errNotPack {
			t.Fatal("declared and actual member sizes differed")
		}
	}
}
