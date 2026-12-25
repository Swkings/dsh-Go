package live2d

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Non-executable fixture bytes only. Expected hash calculated independently
// using the build-pack.mjs recipe. Never replace the production pin.
const fixturePin = "6f75b1a90e95abbfc4a83b7a8d1b7bac9e3f1d19add17d97f3e0e93c91f4b096"
const fixtureCore = "runtime/live2dcubismcore.min.js"
const fixtureModel = `{"Version":3,"FileReferences":{"Moc":"m.moc3","Textures":["贴图 1/texture_00.png"],"Expressions":[{"Name":"wave","File":"wave.exp3.json"}],"Motions":{"Idle":[{"File":"idle.motion3.json"}]}}}`

type packEntry struct{ name, data string }

func modelEntries(prefix string) []packEntry {
	return []packEntry{
		{prefix + "m.model3.json", fixtureModel},
		{prefix + "m.moc3", "MOC3\x06"},
		{prefix + "贴图 1/texture_00.png", "texture"},
		{prefix + "wave.exp3.json", "{}"},
		{prefix + "idle.motion3.json", "{}"},
	}
}

func completePack() []packEntry {
	return append(modelEntries("character/"),
		packEntry{"character/character.json", "\ufeff" + `{"name":"鲸鱼娘","author":"某人","license":"CC0","source":"test"}`},
		packEntry{"character/index.json", `["../untrusted.js"]`},
		packEntry{fixtureCore, "core"},
		packEntry{"runtime/shaders/base.frag", "shader"},
		packEntry{"runtime/cubism-framework.js", "fw"},
	)
}

func writeZIP(t *testing.T, files []packEntry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "selection.zip")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(out)
	for _, file := range files {
		header := zip.FileHeader{Name: file.name, Method: zip.Deflate}
		if file.data == "symlink" {
			header.SetMode(os.ModeSymlink | 0777)
		}
		part, err := writer.CreateHeader(&header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(part, file.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func fixtureInstall(t *testing.T, root, companion string, entries []packEntry) *Pack {
	t.Helper()
	p, err := install(t.Context(), root, writeZIP(t, entries), companion, fixturePin)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPackLifecycle(t *testing.T) {
	root := filepath.Join(t.TempDir(), "companion")
	if p, err := Inspect(root); p != nil || err != nil {
		t.Fatal("unexpected installed pack")
	}
	if files, p, err := Open(root); files != nil || p != nil || err != errNotInstalled {
		t.Fatal("opened absent pack")
	}
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	metadata := fixtureInstall(t, root, root, completePack())
	if metadata.Name != "鲸鱼娘" || metadata.Author != "某人" || metadata.License != "CC0" || metadata.Source != "test" || len(metadata.Revision) != 64 {
		t.Fatal("wrong metadata")
	}
	p, err := openPack(root, fixturePin)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if *metadata != p.info {
		t.Fatal("unstable revision")
	}
	raw, err := fs.ReadFile(p, "character/index.json")
	var index []string
	if err != nil || json.Unmarshal(raw, &index) != nil || !reflect.DeepEqual(index, []string{"m.model3.json", "m.moc3", "贴图 1/texture_00.png", "wave.exp3.json", "idle.motion3.json", "character.json", "index.json"}) {
		t.Fatal("incompatible index")
	}
	for _, file := range []string{fixtureCore, "character/m.moc3", "character/character.json", "character/贴图 1/texture_00.png"} {
		f, err := p.Open(file)
		if err != nil {
			t.Fatalf("approved file: %v", err)
		}
		if _, ok := f.(io.ReadSeeker); !ok {
			t.Fatal("not seekable")
		}
		f.Close()
	}
	for _, name := range []string{".", "runtime", "character", "character/../" + fixtureCore, "character/.", "unknown", "/character/character.json", "character/Character.json", `character\m.moc3`} {
		if _, err := p.Open(name); !errors.Is(err, fs.ErrNotExist) {
			t.Fatal("unapproved file accessible")
		}
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if bad, err := Inspect(root); err != nil || bad.Problem != errRuntime.Error() || bad.Name != "" || bad.Revision == "" {
		t.Fatal("bad runtime was not identified")
	}
	if _, _, err := Open(root); err != errRuntime {
		t.Fatal("public API trusted a fixture pin")
	}
	if _, err := Install(t.Context(), root, writeZIP(t, completePack()), root); err != errRuntime {
		t.Fatal("production pin bypassed")
	}
	if err := os.Rename(filepath.Join(root, "pack"), filepath.Join(root, "pack.previous")); err != nil {
		t.Fatal(err)
	}
	restored, err := openPack(root, fixturePin)
	if err != nil || restored.info.Revision != metadata.Revision {
		t.Fatal("incomplete swap not recovered")
	}
	restored.Close()
	if err := Remove(root); err != nil {
		t.Fatal(err)
	}
	if p, err := Inspect(root); p != nil || err != nil {
		t.Fatal("removed pack still present")
	}
}

func TestPackRuntimeBorrowAndIsolation(t *testing.T) {
	parent := t.TempDir()
	room, card, other := filepath.Join(parent, "room"), filepath.Join(parent, "a"), filepath.Join(parent, "b")
	bare := append(modelEntries("大肥鱼/"),
		packEntry{"大肥鱼/run.js", "ignored"}, packEntry{"大肥鱼/project.cmo3", "ignored"},
		packEntry{"大肥鱼/.DS_Store", "ignored"}, packEntry{"__MACOSX/._m.moc3", "ignored"})
	if _, err := install(t.Context(), card, writeZIP(t, bare), room, fixturePin); err != errNoRuntime {
		t.Fatalf("no runtime: %v", err)
	}
	original := fixtureInstall(t, room, room, completePack())
	first := fixtureInstall(t, card, room, bare)
	if first.Name != "m" || first.Revision == original.Revision {
		t.Fatal("wrong bare character")
	}
	raw, err := os.ReadFile(filepath.Join(card, "pack/character/character.json"))
	var selected struct{ Model string }
	if err != nil || json.Unmarshal(raw, &selected) != nil || selected.Model != "m.model3.json" {
		t.Fatal("missing synthesized metadata")
	}
	for _, name := range []string{"run.js", "project.cmo3", ".DS_Store", "__MACOSX", "大肥鱼"} {
		if _, err := os.Lstat(filepath.Join(card, "pack/character", name)); !os.IsNotExist(err) {
			t.Fatal("unexpected imported files")
		}
	}
	if err := os.WriteFile(filepath.Join(room, "pack", fixtureCore), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := install(t.Context(), other, writeZIP(t, bare), room, fixturePin); err != errNoRuntime {
		t.Fatal("borrowed an unpinned runtime")
	}
	if err := Remove(room); err != nil {
		t.Fatal(err)
	}
	if p, err := openPack(card, fixturePin); err != nil {
		t.Fatal("removed another character's runtime")
	} else {
		p.Close()
	}
	nested := append(modelEntries("character/models/"), modelEntries("character/")...)
	nested[5].name = "character/NEW.MODEL3.JSON"
	second := fixtureInstall(t, card, room, nested)
	if second.Name != "NEW" || first.Revision == second.Revision {
		t.Fatal("shallowest model not selected")
	}
	if _, err := os.Stat(filepath.Join(card, "pack/character/m.model3.json")); !os.IsNotExist(err) {
		t.Fatal("stale model preserved")
	}
}

func TestPackRuntimePinAndTampering(t *testing.T) {
	source, err := os.ReadFile("../../app/lib/companion/companion_pack.dart")
	if err != nil || !bytes.Contains(source, []byte("companionRuntimeDigest = '"+runtimePin+"'")) {
		t.Fatal("runtime pin differs from original")
	}
	root := t.TempDir()
	fixtureInstall(t, root, root, completePack())
	opened, err := openPack(root, fixturePin)
	if err != nil {
		t.Fatal(err)
	}
	defer opened.Close()
	file := filepath.Join(root, "pack", fixtureCore)
	stamp, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("evil"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, stamp.ModTime(), stamp.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.ReadFile(opened, fixtureCore); err == nil {
		t.Fatal("served changed code")
	}
	if _, err := openPack(root, fixturePin); err != errRuntime {
		t.Fatalf("runtime not rechecked: %v", err)
	}
}

func TestPackRejectBadZIP(t *testing.T) {
	root := t.TempDir()
	current := fixtureInstall(t, root, root, completePack())
	for _, tc := range []struct {
		name  string
		files []packEntry
		want  error
	}{
		{"traversal", append(completePack(), packEntry{"character/../evil.png", "bad"}), errUnsafe},
		{"absolute", append(completePack(), packEntry{"/outside.png", "bad"}), errUnsafe},
		{"windows", append(completePack(), packEntry{`character\a.png`, "bad"}), errUnsafe},
		{"bare-up", modelEntries("../"), errUnsafe},
		{"unknown-root", append(completePack(), packEntry{"other/readme.txt", "bad"}), errUnsafe},
		{"script", append(completePack(), packEntry{"character/run.js", "bad"}), errForbidden},
		{"html", append(completePack(), packEntry{"character/page.html", "bad"}), errForbidden},
		{"svg", append(completePack(), packEntry{"character/x.svg", "bad"}), errForbidden},
		{"symlink", append(completePack(), packEntry{"character/x.png", "symlink"}), errForbidden},
		{"case-alias", append(completePack(), packEntry{"character/INDEX.json", "bad"}), errUnsafe},
		{"unicode-alias", append(completePack(), packEntry{"character/Á.txt", "a"}, packEntry{"character/A\u0301.txt", "b"}), errUnsafe},
		{"duplicate", append(completePack(), packEntry{"character/m.moc3", "bad"}), errUnsafe},
		{"unapproved-runtime", append(completePack(), packEntry{"runtime/extra.js", "bad"}), errRuntime},
		{"legacy", []packEntry{{"legacy.moc", "legacy"}}, errLegacy},
		{"empty", nil, errNotPack},
		{"not-model", []packEntry{{"m.moc3", "MOC3"}}, errNoModel},
		{"huge-json", append(modelEntries("character/"), packEntry{"character/character.json", strings.Repeat(" ", maxJSONBytes+1)}), errTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := install(t.Context(), root, writeZIP(t, tc.files), root, fixturePin); err != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := install(ctx, root, "", root, fixturePin); err != errCancelled {
		t.Fatal("cancelled import succeeded")
	}
	if _, err := os.Lstat(filepath.Join(root, "pack.staging")); !os.IsNotExist(err) {
		t.Fatal("staging left behind")
	}
	if p, err := openPack(root, fixturePin); err != nil || p.info != *current {
		t.Fatal("rejected input replaced active model")
	} else {
		p.Close()
	}
}
