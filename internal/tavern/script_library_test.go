package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScriptLibraryWriteFailure(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	if _, err := l.ImportGlobalScripts([]byte(`{"type":"script","id":"kept","content":"// test"}`)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(l.dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(l.dir, 0700)
	if f, err := os.CreateTemp(l.dir, "probe-"); err == nil {
		f.Close()
		t.Skip("directory permissions not enforced")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if err := l.DeleteGlobalScript("kept"); err != errShelfStorage {
		t.Fatal(err)
	}
	fresh := &Library{dir: l.dir}
	if rows, err := fresh.GlobalScripts(); err != nil || len(rows) != 1 || rows[0].ID != "kept" {
		t.Fatal(rows, err)
	}
}

func TestScriptLibraryRoundTrip(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	if raw, err := l.ExportGlobalScripts(""); err != nil || string(raw) != "[]" {
		t.Fatal(string(raw), err)
	}
	const single = `{"type":"script","id":"one","content":"throw new Error('inert')","enabled":true}`
	if _, err := l.ImportGlobalScripts([]byte("\ufeff" + single)); err != nil {
		t.Fatal(err)
	}
	entries, err := l.ImportGlobalScripts([]byte(`[
		{"type":"folder","id":"tools","children":[
			{"type":"script","id":"nested","content":"// nested","data":{"count":9007199254740993},
			"button":{"enabled":false,"buttons":[{"name":"Go","visible":true,"foreign":7}]}},
			{"type":"script","id":"one","content":"// second"}],"icon":"book"},
		{"type":"folder","scripts":[{"type":"script","content":""}]}
	]`))
	if err != nil || len(entries) != 2 || !entries[0].Enabled || !entries[0].Folder || entries[0].Children[0].Enabled {
		t.Fatal(entries, err)
	}
	duplicate := entries[0].Children[1].ID
	other := entries[1].ID
	if duplicate == "" || duplicate == "one" || other == "" || entries[1].Children[0].ID == "" {
		t.Fatal("lost generated identities")
	}
	if v, err := l.SetGlobalScriptEnabled("nested", true); err != nil || !v.Enabled {
		t.Fatal(v, err)
	}
	if err := l.SetGlobalScriptOrder("tools", []string{duplicate, "nested"}); err != nil {
		t.Fatal(err)
	}
	if err := l.SetGlobalScriptOrder("", []string{"tools", other, "one"}); err != nil {
		t.Fatal(err)
	}
	blob, err := l.ExportGlobalScripts("")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"children"`, `"foreign": 7`, `"icon": "book"`, `"count": 9007199254740993`} {
		if !strings.Contains(string(blob), want) {
			t.Fatal("missing", want)
		}
	}
	fresh := &Library{dir: l.dir}
	rows, err := fresh.GlobalScripts()
	if err != nil || rows[0].ID != "tools" || rows[0].Children[0].ID != duplicate || !rows[0].Children[1].Enabled {
		t.Fatal(rows, err)
	}
	copyLib := &Library{dir: t.TempDir()}
	if _, err = copyLib.ImportGlobalScripts(blob); err != nil {
		t.Fatal(err)
	}
	if raw, err := copyLib.ExportGlobalScripts(""); err != nil || !bytes.Equal(raw, blob) {
		t.Fatal("changed on round trip", err)
	}
	if err := fresh.DeleteGlobalScript(duplicate); err != nil {
		t.Fatal(err)
	}
	if err := fresh.DeleteGlobalScript("tools"); err != nil {
		t.Fatal(err)
	}
	if _, err = fresh.ExportGlobalScripts("nested"); err != errUnknownScript {
		t.Fatal(err)
	}
	if raw, err := fresh.ExportGlobalScripts("one"); err != nil || raw[0] != '{' || !bytes.Contains(raw, []byte("inert")) {
		t.Fatal(err)
	}
}

func TestScriptLibraryFailedChanges(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	if _, err := l.ImportGlobalScripts([]byte(`[{"type":"script","id":"one","content":""},{"type":"folder","id":"two","scripts":[]}]`)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(l.dir, "scripts.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`null`, `[false]`, `{}`, `[]{}`, `{"type":"folder","scripts":null}`, `{"type":"folder","children":[null]}`,
		`{"type":"script","content":null}`, `{"type":"script","enabled":1,"content":""}`,
		`{"type":"script","content":"","data":null}`, `{"type":"script","content":"","button":{"buttons":[{"name":"x","visible":1}]}}`,
	} {
		if _, err := l.ImportGlobalScripts([]byte(bad)); err != errInvalidScript {
			t.Fatal(bad, err)
		}
	}
	for _, order := range [][]string{{"one"}, {"one", "one"}, {"two", "other"}} {
		if err := l.SetGlobalScriptOrder("", order); err != errScriptOrder {
			t.Fatal(order, err)
		}
	}
	if err := l.SetGlobalScriptOrder("one", nil); err != errScriptOrder {
		t.Fatal(err)
	}
	if _, err := l.SetGlobalScriptEnabled("", true); err != errUnknownScript {
		t.Fatal(err)
	}
	if err := l.DeleteGlobalScript(""); err != errUnknownScript {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, before) {
		t.Fatal("rejected update changed disk", err)
	}
	damaged := []byte(`[{"type":"script","id":"x","content":"a"},{"type":"script","id":"x","content":"b"}]`)
	fixtureFile(t, path, damaged)
	if _, err = l.ImportGlobalScripts(before); err != errShelfStorage {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, damaged) {
		t.Fatal("damaged library overwritten", err)
	}
}
