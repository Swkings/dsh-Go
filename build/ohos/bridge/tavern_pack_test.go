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
		"pack.json": `{"formatVersion":1,"packId":"harbor","packVersion":"1","dshgo":{"cast":[{"id":"captain","card":{"name":"First mate"}}]},"resources":[{"kind":"asset","localId":"map","path":"sub/map"},{"kind":"castCard","localId":"captain","path":"crew"},
		{"kind":"lorebook","localId":"location","path":"location","entries":[{"pointer":"/entries/0","localId":"shore"}]},
		{"kind":"regex","localId":"names","path":"names"}]}`,
		"sub/map":  "asset",
		"location": `{"entries":[{"enabled":true,"constant":true,"content":"shore"}]}`,
		"names":    `{"findRegex":"sea","replaceString":"ocean","placement":[1]}`,
		"crew":     `{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Captain"}}`,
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
	target := map[string]string{"kind": "global"}
	read := func() map[string]any {
		t.Helper()
		v.start("TavernBindings", target)
		return v.result("").(map[string]any)
	}
	initial := read()
	edits := []map[string]any{{"kind": "create", "clientKey": "choice", "packRef": ref}}
	v.start("TavernPreviewBindings", target, initial["token"], edits)
	preview := v.result("").(map[string]any)["bindings"].([]any)[0].(map[string]any)
	if preview["books"] != float64(1) || preview["regexes"] != float64(1) || preview["sourceMap"] != nil || preview["manifest"] != nil || len(read()["bindings"].([]any)) != 0 {
		t.Fatal("preview leaked private data or committed changes")
	}
	for range 2 {
		v.start("TavernSetBindings", target, initial["token"], "bind", edits)
		receipt := v.result("").(map[string]any)
		if receipt["changed"] != true || receipt["operationId"] != "bind" || len(receipt) != 2 {
			t.Fatal("unexpected receipt")
		}
	}
	v.start("TavernSetBindings", target, initial["token"], "stale", edits)
	v.result("tavern/pack-revision-conflict")
	bindings := read()["bindings"].([]any)
	if len(bindings) != 1 || bindings[0].(map[string]any)["bindingId"] == preview["bindingId"] {
		t.Fatal("wrong committed binding")
	}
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
	verifyBindingLinks(t, v, ref, domain, cast["characterId"], bindings[0].(map[string]any)["bindingId"])
	v.start("TavernRemovePack", ref, version["availability"], "remove")
	if v.result("").(map[string]any)["changed"] != true {
		t.Fatal("remove failed")
	}
	if read()["bindings"].([]any)[0].(map[string]any)["unavailable"] != true {
		t.Fatal("withdrawal not reflected")
	}
	v.start("TavernPacks", false)
	if len(v.result("").([]any)) != 0 {
		t.Fatal("removed version still active")
	}
	v.start("TavernExportPack", ref)
	export("gameplay.dshpack", raw.Bytes())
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

func verifyBindingLinks(t *testing.T, v *tavernView, ref, domain, card, global any) {
	t.Helper()
	target := map[string]any{"kind": "character", "cardId": card}
	read := func() map[string]any {
		v.start("TavernBindings", target)
		return v.result("").(map[string]any)
	}
	initial := read()
	choices := initial["targets"].([]any)
	if len(choices) != 1 || choices[0].(map[string]any)["bindingId"] != global {
		t.Fatal("wrong alias choices")
	}
	edits := []map[string]any{{"kind": "create", "clientKey": "crew", "packRef": ref,
		"aliases":     map[string]any{"harbor": global},
		"castImports": map[string]any{"captain": map[string]any{"domainId": domain, "operationId": "create"}},
	}}
	v.start("TavernPreviewBindings", target, initial["token"], edits)
	view := v.result("").(map[string]any)["composition"].(map[string]any)
	entries := view["rows"].([]any)
	if len(entries) != 2 || len(read()["bindings"].([]any)) != 0 {
		t.Fatal("wrong composition or preview changed the character scope")
	}
	draft := entries[1].(map[string]any)
	if draft["cast"] != float64(1) || draft["scope"] != "character" || draft["manifest"] != nil || draft["castImports"] != nil {
		t.Fatal("composition did not limit the response to display data")
	}
	v.start("TavernSetBindings", target, initial["token"], "bind-crew", edits)
	v.result("")
	saved := read()
	b := saved["bindings"].([]any)[0].(map[string]any)
	imported := b["castImports"].(map[string]any)["captain"].(map[string]any)
	if b["aliases"].(map[string]any)["harbor"] != global || imported["operationId"] != "create" || len(imported) != 2 {
		t.Fatal("wrong reference readback")
	}
	v.start("TavernSetBindings", target, saved["token"], "clear", []map[string]any{
		{"kind": "setAliases", "bindingId": b["bindingId"], "aliases": map[string]string{}},
		{"kind": "setCastImports", "bindingId": b["bindingId"], "imports": map[string]string{}},
	})
	v.result("")
	b = read()["bindings"].([]any)[0].(map[string]any)
	if len(b["aliases"].(map[string]any)) != 0 || len(b["castImports"].(map[string]any)) != 0 {
		t.Fatal("empty dictionaries were not applied")
	}
}

func TestTavernPackDraft(t *testing.T) {
	v := openTavern(t)
	v.start("TavernImportCard")
	path := v.stage("card", "Bird.json", []byte(`{"name":"Bird","extensions":{"dshgo":{"v":1,"custom":"private-flag"}}}`))
	card := v.result("").(map[string]any)["id"]
	removedInput(t, path)
	v.start("TavernImportBook")
	path = v.stage("book", "forest.json", []byte(`{"name":"Forest","entries":[{"id":0,"content":"private-book"}]}`))
	book := v.result("").(string)
	removedInput(t, path)
	v.start("TavernPackDraftSources", card)
	sources := v.result("").([]any)
	if len(sources) != 1 || sources[0].(map[string]any)["id"] != book {
		t.Fatal("missing draft source")
	}
	req := map[string]any{"cardId": card, "packId": "bird", "packVersion": "1", "bookIds": []string{book}}
	v.start("TavernPreviewPackDraft", req)
	preview := v.result("").(map[string]any)
	if len(preview) != 5 || preview["hasDefinition"] != true || preview["entries"] != float64(1) {
		t.Fatal("unexpected draft summary")
	}
	v.start("TavernExportPackDraft", req, "wrong")
	v.result("tavern/pack-draft-stale")
	v.start("TavernExportPackDraft", req, preview["previewId"])
	v.answer(v.next("export.cache"), v.cache)
	cmd := v.next("export.save")
	if cmd.Value == nil || *cmd.Value != "gameplay.dshpack" {
		t.Fatal("invalid export name")
	}
	path = filepath.Join(v.cache, "dsh-document-export", *cmd.Value)
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v.answer(cmd, "saved")
	if v.result("") != true {
		t.Fatal("export receipt")
	}
	removedInput(t, path)
	v.start("TavernImportPack")
	path = v.stage("pack", "bird.dshpack", archive)
	version := v.result("").(map[string]any)["version"].(map[string]any)
	if version["externalPackId"] != "bird" || version["manifest"] != nil {
		t.Fatal("exported pack not portable")
	}
	removedInput(t, path)
}
