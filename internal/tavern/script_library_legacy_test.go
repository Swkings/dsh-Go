package tavern

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestScriptLibrarySettingsProjection(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	if _, err := l.ImportGlobalScripts([]byte(`{"type":"script","id":"same","content":"local","data":{"v":0}}`)); err != nil {
		t.Fatal(err)
	}
	before, err := l.ExportGlobalScripts("same")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := l.ImportGlobalScripts([]byte("\ufeff" + `{
		"version":1,
		"settings":{"model":"excluded"},"globalVariables":{"v":"excluded"},
		"scriptLibrary":[
			{"type":"folder","id":"tools","enabled":false,"children":[
				{"type":"script","id":"same","enabled":true,"content":"old","data":{"v":"excluded"},
				 "button":{"enabled":false,"icon":"book","buttons":[{"name":"excluded"}]}},
				{"type":"script","id":"other","content":"other","data":{"v":"excluded"},"button":{"buttons":[{"name":"kept"}]}}
			]},
			{"type":"script","id":"bare","content":"bare"}
		],
		"scriptData":{"same":{"v":9007199254740993},"tools":{"v":"excluded"},"orphan":"excluded"},
		"scriptButtons":{"same":[{"name":"new","visible":false,"foreign":7}],"tools":[{"name":"excluded"}],
		                 "bare":[{"name":"added"}],"orphan":"excluded"}
	}`))
	if err != nil || len(rows) != 2 || rows[0].Enabled || len(rows[0].Children) != 2 {
		t.Fatal(rows, err)
	}
	id := rows[0].Children[0].ID
	if id == "" || id == "same" {
		t.Fatal("colliding source identity not remapped")
	}
	fresh := &Library{dir: l.dir}
	if now, err := fresh.ExportGlobalScripts("same"); err != nil || !bytes.Equal(now, before) {
		t.Fatal("existing entry changed", err)
	}
	if raw, err := os.ReadFile(filepath.Join(l.dir, "scripts.json")); err != nil || bytes.Contains(raw, []byte("excluded")) {
		t.Fatal("unrelated settings or stale data copied", err)
	}
	for key, want := range map[string][]string{
		id:      {`"v": 9007199254740993`, `"enabled": false`, `"icon": "book"`, `"visible": false`, `"foreign": 7`, `"name": "new"`},
		"bare":  {`"name": "added"`},
		"other": {`"name": "kept"`},
	} {
		raw, err := fresh.ExportGlobalScripts(key)
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range want {
			if !bytes.Contains(raw, []byte(field)) {
				t.Fatalf("missing %s on %s", field, key)
			}
		}
	}
}

func TestScriptLibraryInvalidSettings(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	const script = `{"type":"script","id":"x","content":"kept"}`
	if _, err := l.ImportGlobalScripts([]byte(script)); err != nil {
		t.Fatal(err)
	}
	before, err := l.ExportGlobalScripts("")
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"version":1}`, `{"scriptLibrary":[]}`, `{"version":2,"scriptLibrary":[]}`,
		`{"version":"1","scriptLibrary":[]}`, `{"version":1,"scriptLibrary":{}}`,
		`{"version":1,"type":null,"scriptLibrary":[]}`,
		`{"version":1,"scriptLibrary":[{"type":"script","content":"missing ID"}]}`,
		`{"version":1,"scriptLibrary":[{"type":"folder","id":"x","scripts":[` + script + `]}]}`,
		`{"version":1,"scriptLibrary":[` + script + `,` + script + `]}`,
		`{"version":1,"scriptLibrary":[],"scriptData":null}`,
		`{"version":1,"scriptLibrary":[],"scriptButtons":[]}`,
		`{"version":1,"scriptLibrary":[` + script + `],"scriptData":{"x":false}}`,
		`{"version":1,"scriptLibrary":[` + script + `],"scriptButtons":{"x":[{}]}}`,
	} {
		if _, err := l.ImportGlobalScripts([]byte(bad)); err != errInvalidScript {
			t.Fatal(bad, err)
		}
	}
	if after, err := l.ExportGlobalScripts(""); err != nil || !bytes.Equal(before, after) {
		t.Fatal("invalid settings changed library", err)
	}
}
