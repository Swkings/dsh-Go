//go:build server && ohos

package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestTavernPackDocuments(t *testing.T) {
	var raw bytes.Buffer
	z := zip.NewWriter(&raw)
	for path, text := range map[string]string{
		"pack.json": `{"formatVersion":1,"packId":"harbor","packVersion":"1","resources":[{"kind":"asset","localId":"map","path":"sub/map"}]}`,
		"sub/map":   "asset",
	} {
		w, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	v := openTavern(t)
	v.start("TavernImportPack")
	path := v.stage("pack", "harbor.dshpack", raw.Bytes())
	version := v.result("").(map[string]any)["version"].(map[string]any)
	removedInput(t, path)
	if version["manifestRaw"] != nil || version["inspection"] != nil || version["manifest"] != nil {
		t.Fatal("raw content escaped")
	}
	ref := version["ref"]
	export := func(name string, data []byte) {
		t.Helper()
		v.answer(v.next("export.cache"), v.cache)
		cmd := v.next("export.save")
		if cmd.Value == nil || *cmd.Value != name {
			t.Fatal("unexpected export name")
		}
		got, err := os.ReadFile(filepath.Join(v.cache, "dsh-document-export", name))
		if err != nil || !bytes.Equal(got, data) {
			t.Fatal("changed document", err)
		}
		v.answer(cmd, "saved")
		if v.result("") != true {
			t.Fatal("export failed")
		}
	}
	v.start("TavernExportPackResource", ref, "sub/map")
	v.result("tavern/pack-missing")
	v.start("TavernExportPackResource", ref, "map")
	export("resource.bin", []byte("asset"))
	v.start("TavernRemovePack", ref, version["availability"], "remove")
	if v.result("").(map[string]any)["changed"] != true {
		t.Fatal("remove failed")
	}
	v.start("TavernPacks", false)
	if len(v.result("").([]any)) != 0 {
		t.Fatal("removed version still active")
	}
	v.start("TavernExportPack", ref)
	export("gameplay.dshpack", raw.Bytes())
}
