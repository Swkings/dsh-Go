//go:build server && ohos

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTavernExportPackCard(t *testing.T) {
	v := openTavern(t)
	v.start("TavernCreateCard", "Map", "Coastal route", "")
	id := v.result("").(map[string]any)["id"]
	var raw bytes.Buffer
	z := zip.NewWriter(&raw)
	for name, content := range map[string]string{
		"pack.json":  `{"formatVersion":1,"packId":"route","packVersion":"1","dshgo":{"v":1,"director":{"every":4}},"resources":[{"kind":"lorebook","localId":"port","path":"book.json","entries":[{"pointer":"/entries/0","localId":"dock"}]},{"kind":"regex","localId":"names","path":"names.json"}]}`,
		"book.json":  `{"entries":[{"enabled":true,"constant":true,"content":"coastal-beacon","keys":["guide"]}]}`,
		"names.json": `{"findRegex":"private-unselected","replaceString":"ocean","placement":[1]}`,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	v.start("TavernImportPack")
	path := v.stage("pack", "route.dshpack", raw.Bytes())
	ref := v.result("").(map[string]any)["version"].(map[string]any)["ref"]
	removedInput(t, path)
	target := map[string]any{"kind": "global"}
	v.start("TavernBindings", target)
	initial := v.result("").(map[string]any)
	v.start("TavernSetBindings", target, initial["token"], "enabled", []map[string]any{{"kind": "create", "clientKey": "choice", "packRef": ref}})
	v.result("")
	v.start("TavernPackCardSources", id, "")
	options := v.result("").(map[string]any)
	var book any
	for _, offer := range options["offers"].([]any) {
		row := offer.(map[string]any)
		if row["kind"] == "lorebook" {
			book = row["id"]
		}
	}
	if book == nil {
		t.Fatal("missing book")
	}
	req := map[string]any{"cardId": id, "sourceId": options["sourceId"], "resourceIds": []any{book}}
	v.start("TavernPreviewPackCard", req)
	summary := v.result("").(map[string]any)
	if summary["books"] != float64(1) || summary["regexes"] != float64(0) {
		t.Fatal("unexpected preview")
	}
	v.start("TavernExportPackCard", req, "stale")
	v.result("tavern/pack-card-stale")
	v.start("TavernExportPackCard", req, summary["previewId"])
	v.answer(v.next("export.cache"), v.cache)
	cmd := v.next("export.save")
	if cmd.Value == nil || *cmd.Value != "character.json" {
		t.Fatal("export filename")
	}
	path = filepath.Join(v.cache, "dsh-document-export", *cmd.Value)
	data, err := os.ReadFile(path)
	var card struct {
		Spec string `json:"spec"`
	}
	if err != nil || json.Unmarshal(data, &card) != nil || card.Spec != "chara_card_v3" ||
		!bytes.Contains(data, []byte("coastal-beacon")) || bytes.Contains(data, []byte("private-unselected")) ||
		bytes.Contains(data, []byte("dshgo_export_sources")) {
		t.Fatal("unexpected portable card")
	}
	v.answer(cmd, "saved")
	if v.result("") != true {
		t.Fatal("export receipt")
	}
	removedInput(t, path)
}
