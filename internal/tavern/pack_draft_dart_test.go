package tavern

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestDartTavernPackDraft(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	source := &Library{dir: t.TempDir()}
	t.Cleanup(source.Close)
	const declaration = `{"v":1,"state":{
		"schema":{"type":"object","properties":{"航/a~b":{"type":"integer","default":9007199254740993}}},
		"init":{"航/a~b":9007199254740993}
	},"future":[null,9007199254740993]}`
	card, err := source.Import([]byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":{
		"name":"private-name","description":"private-bio","first_mes":"private-greeting",
		"extensions":{"foreign":"private-extension","dshgo":` + declaration + `},
		"character_book":{"entries":[{"id":1,"keys":["x"],"content":"private-embedded","enabled":true}]}
	}}`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = source.New(card.ID, "", `{"user_name":"private-user","chat_metadata":{"variables":{"x":"private-state"}}}
{"name":"private-name","mes":"private-transcript"}`)
	if err != nil {
		t.Fatal(err)
	}
	importBook := func(raw []byte) string {
		t.Helper()
		id, err := source.ImportBook(raw)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	importBook([]byte(`{"entries":{"0":{"uid":0,"content":"private-unselected"}}}`))
	first := []byte("\uFEFF{\r\n" + `"name":"海岛","entries":{
		"a/b~c":{"uid":9,"content":"港口","foreign":9007199254740993},
		"7":{"uid":4,"content":"群岛"}
	}` + "\r\n}\r\n")
	second := []byte(`{"entries":[
		{"id":"same","enabled":true,"keys":["a"],"content":"superseded"},
		{"id":"other","enabled":false,"keys":["b"],"content":"independent"},
		{"id":"same","enabled":true,"keys":["c"],"content":"winner"}
	]}` + "\n")
	req := PackDraftRequest{
		CardID: card.ID, PackID: "群岛", PackVersion: "v1",
		SchemaRoots: []string{"/航~1a~0b"}, BookIDs: []string{importBook(first), importBook(second)},
	}
	preview, err := source.PreviewPackDraft(req)
	if err != nil || preview.PreviewID == "" || !preview.HasDefinition || preview.Resources != 2 ||
		preview.Entries != 4 || bytes.Contains(encoded(preview), []byte("private-")) {
		t.Fatal("incorrect draft summary", err)
	}
	raw, err := source.ExportPackDraft(req, preview.PreviewID)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := source.Packs(true); err != nil || len(rows) != 0 {
		t.Fatal("draft export changed the source catalog", err)
	}

	// Only the declaration and selected books travel. Duplicate array IDs
	// retain all source bytes but only the last matching row is addressable.
	want := storyJSON([]byte(`{
		"formatVersion":1,"packId":"群岛","packVersion":"v1","dshgo":` + declaration + `,
		"schemaPatches":[{"path":"/航~1a~0b","node":{"type":"integer","default":9007199254740993}}],
		"references":[],"resources":[
			{"localId":"lorebook-1","kind":"lorebook","path":"lorebooks/1.json","entries":[
				{"localId":"entry-7","pointer":"/entries/7"},
				{"localId":"entry-a/b~c","pointer":"/entries/a~1b~0c"}
			]},
			{"localId":"lorebook-2","kind":"lorebook","path":"lorebooks/2.json","entries":[
				{"localId":"entry-same","pointer":"/entries/2"},
				{"localId":"entry-other","pointer":"/entries/1"}
			]}
		]
	}`))
	p, err := decodePack(raw)
	if err != nil || len(p.files) != 3 || !stateEqual(p.manifest, want) {
		t.Fatal("unexpected draft contents or entry mapping", err)
	}
	dest := &Library{dir: t.TempDir()}
	t.Cleanup(dest.Close)
	installed, err := dest.ImportPack(t.Context(), raw)
	if err != nil || installed.Reused || installed.Version.Digest != p.digest {
		t.Fatal("Go could not install the draft unchanged", err)
	}
	reopened, err := dest.ExportPack(installed.Version.Ref)
	if err != nil || !bytes.Equal(reopened, raw) {
		t.Fatal("Go changed the draft archive", err)
	}
	rows := dartPackCatalog(t, root, filepath.Join(t.TempDir(), "dart"), reopened)
	if len(rows) != 1 || rows[0].Removed || rows[0].ExternalPackID != req.PackID ||
		rows[0].Ref.PackVersion != req.PackVersion || rows[0].Digest != p.digest ||
		rows[0].ManifestRaw != p.manifestRaw || !bytes.Equal(rows[0].Archive, raw) || len(rows[0].Resources) != 2 {
		t.Fatal("Dart changed the draft identity, manifest or archive")
	}
	for id, original := range map[string][]byte{"lorebook-1": first, "lorebook-2": second} {
		data, ext, err := dest.PackResource(installed.Version.Ref, id)
		if err != nil || ext != "json" || !bytes.Equal(data, original) || !bytes.Equal(rows[0].Resources[id], original) {
			t.Fatalf("%s changed during installation: %v", id, err)
		}
	}
}
