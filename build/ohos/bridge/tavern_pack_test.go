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
		"pack.json": `{"formatVersion":1,"packId":"harbor","packVersion":"1","dshgo":{"cast":[{"id":"captain","card":{"name":"First mate"}}]},"resources":[{"kind":"asset","localId":"map","path":"sub/map"},{"kind":"castCard","localId":"captain","path":"crew"}]}`,
		"sub/map":   "asset",
		"crew":      `{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Captain"}}`,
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
	domain := version["availability"].(map[string]any)["domainId"]
	v.start("TavernReadPackCast", domain, "create")
	if v.result("") != nil {
		t.Fatal("unexpected mapping")
	}
	v.start("TavernImportPackCast", ref, "captain", domain, "create")
	cast := v.result("").(map[string]any)
	if cast["historyPending"] != false || cast["characterId"] == "" {
		t.Fatal("missing adoption")
	}
	v.start("TavernReadPackCast", domain, "create")
	if v.result("").(map[string]any)["characterId"] != cast["characterId"] {
		t.Fatal("mapping changed")
	}
	v.start("TavernShelf")
	cards := v.result("").([]any)
	if len(cards) != 1 || cards[0].(map[string]any)["card"].(map[string]any)["id"] != cast["characterId"] {
		t.Fatal("shelf differs from receipt")
	}
	v.start("TavernImportPackMember", ref, "captain", domain, "create")
	v.result("tavern/pack-operation-conflict")
	v.start("TavernImportPackMember", ref, "captain", domain, "member")
	member := v.result("").(map[string]any)
	if member["fromManifest"] != true || member["characterId"] == cast["characterId"] {
		t.Fatal("ambiguous role")
	}
	v.start("TavernShelf")
	if len(v.result("").([]any)) != 2 {
		t.Fatal("expected two independent characters")
	}
}
