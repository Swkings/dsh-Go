//go:build server && ohos

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTavernScriptDocuments(t *testing.T) {
	v := openTavern(t)
	v.start("TavernImportGlobalScripts")
	path := v.stage("script", "scripts.json", []byte(`[{"type":"script","name":"First","content":"throw Error('never run on import')"},{"type":"script","name":"Second","content":"void 0"}]`))
	if v.result("") != true {
		t.Fatal("missing import receipt")
	}
	removedInput(t, path)
	v.start("TavernGlobalScripts")
	items := v.result("").([]any)
	first := items[0].(map[string]any)
	if first["content"] != nil || first["name"] != "First" {
		t.Fatal("library listing must only include metadata")
	}
	a, b := first["id"].(string), items[1].(map[string]any)["id"].(string)
	v.start("TavernSetGlobalScriptEnabled", a, true)
	v.result("")
	v.start("TavernSetGlobalScriptOrder", "", []string{b, a})
	v.result("")
	v.start("TavernExportGlobalScripts", "")
	v.answer(v.next("export.cache"), v.cache)
	cmd := v.next("export.save")
	if cmd.Value == nil || *cmd.Value != "scripts.json" {
		t.Fatal("unexpected export name")
	}
	path = filepath.Join(v.cache, "dsh-document-export", *cmd.Value)
	data, err := os.ReadFile(path)
	var rows []struct {
		ID      string
		Enabled bool
	}
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 2 || rows[0].ID != b || !rows[1].Enabled || !bytes.Contains(data, []byte("never run on import")) {
		t.Fatal("export lost script or order")
	}
	v.answer(cmd, "saved")
	if v.result("") != true {
		t.Fatal("missing export receipt")
	}
	v.start("TavernDeleteGlobalScript", a)
	v.result("")
	v.start("TavernExportGlobalScripts", a)
	v.result("tavern/unknown-script")
}
