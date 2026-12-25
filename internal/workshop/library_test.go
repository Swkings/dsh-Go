package workshop

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testLibrary(t *testing.T) (*Library, string) {
	t.Helper()
	old := BuiltinPets
	BuiltinPets = os.DirFS("../../app/assets/pets")
	t.Cleanup(func() { BuiltinPets = old })
	return &Library{}, t.TempDir()
}

func run(t *testing.T, l *Library, dir string, cmd object) object {
	t.Helper()
	out, err := l.Run(t.Context(), dir, cmd)
	if err != nil {
		t.Fatal(cmd["action"], err)
	}
	return out
}

func TestBuiltins(t *testing.T) {
	l, dir := testLibrary(t)
	entries := run(t, l, dir, object{"action": "library"})["entries"].([]Entry)
	if len(entries) != 8 {
		t.Fatal("expected five themes and three pets")
	}
	for _, e := range entries {
		if !e.Builtin || !e.Installed || e.Active {
			t.Fatal("bad initial state")
		}
		cmd := object{"kind": e.Kind, "id": e.ID, "sha256": e.SHA, "local": true, "action": "preview"}
		if !strings.HasPrefix(str(run(t, l, dir, cmd)["image"]), "data:image/png;base64,") {
			t.Fatal("missing preview")
		}
		cmd["action"] = "apply"
		run(t, l, dir, cmd)
		d := obj(run(t, l, dir, object{"action": "appearance"})[e.Kind])
		if obj(d["manifest"])["id"] != e.ID || !d["entry"].(Entry).Active {
			t.Fatal("wrong active item")
		}
		cmd["action"] = "uninstall"
		if _, err := l.Run(t.Context(), dir, cmd); err != builtin {
			t.Fatal("removed bundled pack")
		}
	}
	for _, kind := range []string{"theme", "pet"} {
		run(t, l, dir, object{"action": "apply", "kind": kind, "id": ""})
	}
	if len(run(t, l, dir, object{"action": "appearance"})) != 0 {
		t.Fatal("appearance not reset")
	}
}

func zipBytes(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for k, b := range files {
		f, err := w.Create(k)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if w.Close() != nil {
		t.Fatal("zip close")
	}
	return buf.Bytes()
}

func TestLocalImport(t *testing.T) {
	l, dir := testLibrary(t)
	path := filepath.Join(dir, "input.zip")
	raw, err := fs.ReadFile(BuiltinPets, "deepy-whale/pack.json")
	if err != nil {
		t.Fatal(err)
	}
	var m object
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["id"] = "local-pet"
	m["private"] = "local-only"
	files := map[string][]byte{"wrapper/unrelated.txt": []byte("local-only")}
	for _, v := range obj(m["animations"]) {
		a := obj(v)
		a["private"] = "local-only"
		name := str(a["sheet"])
		files["wrapper/"+name], err = fs.ReadFile(BuiltinPets, "deepy-whale/"+name)
		if err != nil {
			t.Fatal(err)
		}
	}
	files["wrapper/pack.json"], _ = json.Marshal(m)
	if os.WriteFile(path, zipBytes(t, files), 0600) != nil {
		t.Fatal("write")
	}
	stage, err := l.Import(t.Context(), dir, path)
	if err != nil {
		t.Fatal(err)
	}
	if obj(stage["manifest"])["private"] != nil {
		t.Fatal("unrelated metadata present")
	}
	if os.WriteFile(path, []byte("changed"), 0600) != nil {
		t.Fatal("replace")
	}
	run(t, l, dir, object{"action": "install", "importId": stage["importId"]})
	e := stage["entry"].(Entry)
	cmd := object{"action": "apply", "kind": "pet", "id": "local-pet", "sha256": e.SHA}
	run(t, l, dir, cmd)
	reloaded := &Library{}
	data := run(t, reloaded, dir, object{"action": "appearance"})
	if len(obj(data["pet"])["assets"].(map[string]string)) == 0 {
		t.Fatal("missing pet sheets")
	}
	spec, sheet, err := reloaded.OverlayAnimation(dir, "idle", 120, false)
	if err != nil || len(sheet) == 0 || bytes.Contains(spec, []byte("local-only")) || bytes.Contains(spec, []byte("sheet")) {
		t.Fatal("overlay did not isolate the active animation", err)
	}
	dest := filepath.Join(dir, "save.zip")
	if err = l.Export(t.Context(), dir, cmd, dest); err != nil {
		t.Fatal(err)
	}
	if err = l.Export(t.Context(), dir, cmd, dest); err == nil {
		t.Fatal("overwrote destination")
	}
	b, err := os.ReadFile(dest)
	if err != nil || bytes.Contains(b, []byte("local-only")) {
		t.Fatal("leaked unrelated metadata")
	}
	if _, err = unpack(b); err != nil {
		t.Fatal(err)
	}
	cmd["action"] = "uninstall"
	run(t, l, dir, cmd)
	if len(run(t, l, dir, object{"action": "appearance"})) != 0 {
		t.Fatal("appearance not reset")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = l.Run(ctx, dir, cmd); err != context.Canceled {
		t.Fatal("ignored cancellation")
	}
}

func TestImportReplacementRequiresViewedRevision(t *testing.T) {
	l, dir := testLibrary(t)
	path := filepath.Join(dir, "input.zip")
	stage := func(name string) object {
		b := zipBytes(t, map[string][]byte{"theme.json": []byte(`{"schema":1,"id":"my-theme","name":"` + name + `"}`)})
		if os.WriteFile(path, b, 0600) != nil {
			t.Fatal("write")
		}
		result, err := l.Import(t.Context(), dir, path)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	old := stage("A")
	run(t, l, dir, object{"action": "install", "importId": old["importId"]})
	hash := old["entry"].(Entry).SHA
	run(t, l, dir, object{"action": "apply", "kind": "theme", "id": "my-theme", "sha256": hash})
	pending := stage("B")
	latest := stage("C")
	cmd := object{"action": "install", "importId": pending["importId"], "replace": true, "installedHash": hash}
	if _, err := l.Run(t.Context(), dir, cmd); err != conflict {
		t.Fatal("accepted expired selection", err)
	}
	cmd["importId"], cmd["installedHash"] = latest["importId"], "changed"
	if _, err := l.Run(t.Context(), dir, cmd); err != conflict {
		t.Fatal("accepted stale target", err)
	}
	cmd["replace"], cmd["installedHash"] = false, hash
	if _, err := l.Run(t.Context(), dir, cmd); err != conflict {
		t.Fatal("replaced without approval", err)
	}
	cmd["replace"] = true
	run(t, l, dir, cmd)
	data := run(t, l, dir, object{"action": "appearance"})
	if obj(obj(data["theme"])["manifest"])["name"] != "C" {
		t.Fatal("active revision not updated")
	}
	if _, err := l.Run(t.Context(), dir, object{"action": "uninstall", "kind": "theme", "id": "my-theme", "sha256": hash}); err != conflict {
		t.Fatal("uninstalled newer revision")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.zip"))
	if len(files) != 2 {
		t.Fatal("stale ZIP")
	}
}

func TestRejectUnsafeArchive(t *testing.T) {
	valid := []byte(`{"schema":1,"id":"test","name":"Name"}`)
	for _, names := range [][]string{{"../escape"}, {"alias", "ALIAS"}, {"_é", "_e\u0301"}, {"pack.json"}, {"photos\\a.png"}, {"wrap/theme.json"}} {
		files := map[string][]byte{"theme.json": valid}
		for _, name := range names {
			files[name] = []byte("unused")
		}
		if _, err := unpack(zipBytes(t, files)); err != badPack {
			t.Fatal("accepted", names, err)
		}
	}
	for _, extra := range []string{`"\u0069d":"other"`, `"surfaces":{"backdropImage":"https://elsewhere.invalid/p.png"}`, `"palette":{"seed":"#abc"}`, `"emptyState":{"heroStyle":"customImage"}`, `"typography":{"uiFont":"bad.ttf"}`, `"surfaces":{"backdropImage":"a.png"}`} {
		manifest := append([]byte(`{"schema":1,"id":"test","name":"Name",`), []byte(extra+"}")...)
		if _, err := unpack(zipBytes(t, map[string][]byte{"theme.json": manifest, "bad.ttf": []byte("not a font"), "a.png": []byte("not an image")})); err != badPack {
			t.Fatal("accepted", extra, err)
		}
	}
	raw := zipBytes(t, map[string][]byte{"theme.json": valid})
	raw[30] = 'X'
	if _, err := unpack(raw); err != badPack {
		t.Fatal("accepted mismatched local header", err)
	}
}
