package tavern

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestPackDraftPartsDeclaration(t *testing.T) {
	const own = `{"v":1,"unknown":[null,9007199254740993],"state":{
		"schema":{"type":["object","null"],"properties":{
			"a":{"type":"boolean"},
			"a/b":{"properties":{"~":{"type":"integer","maximum":9007199254740993}}},
			"":{"type":"null"}
		}},
		"init":{"a":true}
	}}`
	const data = `{"name":"private-card","character_book":{"entries":{"hidden":{}}},
		"extensions":{"dshgo":` + own + `,"DSHGo":"private-neighbor","regex_scripts":["private-rule"]},
		"Extensions":{"dshgo":"private-extension"}}`
	req := PackDraftRequest{CardID: "private-card-id", PackID: "\uFEFFpack", PackVersion: " v1 ", SchemaRoots: []string{"/a~1b/~0", "/a", "/"}}
	for _, card := range []string{
		`{"spec":"chara_card_v3","data":` + data + `,"Data":{"extensions":{"dshgo":"private-candidate"}}}`,
		`{"spec":"chara_card_v2","data":` + data + `,"extensions":{"dshgo":"private-outer"}}`,
		data,
	} {
		manifest, files, err := draftPackParts([]byte(card), req, nil)
		if err != nil || len(files) != 0 || len(manifest) != 7 || manifest["packId"] != req.PackID ||
			manifest["packVersion"] != req.PackVersion || !reflect.DeepEqual(manifest["dshgo"], storyJSON([]byte(own))) {
			t.Fatal("declaration or identity changed", err)
		}
		expected := storyJSON([]byte(`[{"path":"/a~1b/~0","node":{"type":"integer","maximum":9007199254740993}},
			{"path":"/a","node":{"type":"boolean"}},{"path":"/","node":{"type":"null"}}]`))
		if !reflect.DeepEqual(manifest["schemaPatches"], expected) || !reflect.DeepEqual(manifest["references"], []any{}) ||
			!reflect.DeepEqual(manifest["resources"], []any{}) || bytes.Contains(encoded(manifest), []byte("private-")) {
			t.Fatal("unexpected manifest content")
		}
	}
	for _, tc := range []struct {
		card    string
		present bool
	}{
		{`{"name":"Flat","data":{"extensions":{"dshgo":{}}}}`, false},
		{`{"name":"Flat","spec":null,"data":{"extensions":{"dshgo":{}}}}`, false},
		{`{"name":"Flat","extensions":{"DshGo":{}}}`, false},
		{`{"name":"Flat","extensions":{"dshgo":null}}`, true},
	} {
		req.SchemaRoots = nil
		m, _, err := draftPackParts([]byte(tc.card), req, nil)
		if raw, ok := m["dshgo"]; err != nil || ok != tc.present || raw != nil {
			t.Fatal("absent and explicit null must remain distinct", err)
		}
	}
}

func TestPackDraftPartsSchema(t *testing.T) {
	card := []byte(`{"name":"Pilot","extensions":{"dshgo":{"state":{"schema":{"type":"object","properties":{
		"parent":{"properties":{"child":{"type":"integer"}}},
		"list":{"type":"array","items":{"type":"integer"}},
		"invalid":{"type":"number","properties":{"child":{}}}
	}}}}}}`)
	req := PackDraftRequest{PackID: "sea", PackVersion: "1"}
	for _, roots := range [][]string{
		{"parent"}, {"/parent~"}, {"/parent~2"}, {"/absent"}, {"/parent/none"}, {"/list/0"}, {"/invalid/child"},
		{"/parent", "/parent"}, {"/parent", "/parent/child"}, {"/parent/child", "/parent"}, {"", "/parent"}, {"/parent", ""},
	} {
		req.SchemaRoots = roots
		if manifest, files, err := draftPackParts(card, req, nil); err != errPackDraftSchema || manifest != nil || files != nil {
			t.Fatal("invalid draft roots yielded a partial result", roots, err)
		}
	}
	req.SchemaRoots = []string{""}
	if _, _, err := draftPackParts([]byte(`{"name":"bare"}`), req, nil); err != errPackDraftSchema {
		t.Fatal("invented a schema for an empty root", err)
	}
	m, _, err := draftPackParts(card, req, nil)
	if err != nil {
		t.Fatal(err)
	}
	patches := packRows(m["schemaPatches"])
	schema := m["dshgo"].(storyObject)["state"].(storyObject)["schema"]
	if len(patches) != 1 || patches[0]["path"] != "" || !reflect.DeepEqual(patches[0]["node"], schema) {
		t.Fatal("empty pointer did not select the entire schema")
	}
}

func TestPackDraftPartsBooks(t *testing.T) {
	const st = `{"name":"sea","entries":{"a/~":{"uid":4},"7":{"uid":4},"":{"uid":4}},"future":9007199254740993}`
	const legacy = `{"format":"dshgo-lorebook","version":1,"stWorldName":"private-world","book": ` + st + ` }`
	const array = "\uFEFF" + `{"entries":[{"id":"ship","content":"old"},{"id":"sea"},
		{"id":"ship","content":"new"},{"id":"9007199254740993"},{"id":null}]}`
	req := PackDraftRequest{CardID: "private-card", PackID: "pilot", PackVersion: "1", BookIDs: []string{"private-one", "private-two"}}
	card := []byte(`{"name":"private-card","extensions":{"dshgo":{"v":1}}}`)
	var first []byte
	for range 2 {
		m, files, err := draftPackParts(card, req, [][]byte{[]byte(legacy), []byte(array)})
		if err != nil || len(files) != 2 || string(files["lorebooks/1.json"]) != st || string(files["lorebooks/2.json"]) != array {
			t.Fatal("selected books did not preserve their original bytes", err)
		}
		want := storyJSON([]byte(`[
			{"localId":"lorebook-1","kind":"lorebook","path":"lorebooks/1.json","entries":[
				{"localId":"entry-7","pointer":"/entries/7"},
				{"localId":"entry-a/~","pointer":"/entries/a~1~0"},
				{"localId":"entry-","pointer":"/entries/"}]},
			{"localId":"lorebook-2","kind":"lorebook","path":"lorebooks/2.json","entries":[
				{"localId":"entry-4","pointer":"/entries/4"},
				{"localId":"entry-ship","pointer":"/entries/2"},
				{"localId":"entry-sea","pointer":"/entries/1"},
				{"localId":"entry-9007199254740993","pointer":"/entries/3"}]}
		]`))
		if !reflect.DeepEqual(m["resources"], want) || bytes.Contains(encoded(m), []byte("private-")) {
			t.Fatal("incorrect entry identities or source metadata exposed")
		}
		raw, err := encodePack(m, files)
		if err != nil || first != nil && !bytes.Equal(first, raw) {
			t.Fatal("generated ZIP is not reproducible", err)
		}
		first = raw
		pack, err := decodePack(raw)
		if err != nil || len(pack.files) != 3 || pack.manifest["formatVersion"] != json.Number("1") {
			t.Fatal("generated ZIP is not a valid package", err)
		}
		if _, err = inspectPack(pack); err != nil {
			t.Fatal("generated mappings failed inspection", err)
		}
	}
}

func TestPackDraftPartsInvalidSources(t *testing.T) {
	req := PackDraftRequest{PackID: "sea", PackVersion: "1"}
	for _, card := range []string{`null`, `{"spec":"chara_card_v3","data":null}`, `{"extensions":[]}`, `{}{}`, "\xff"} {
		if _, _, err := draftPackParts([]byte(card), req, nil); err != errCard {
			t.Fatal("invalid character accepted", err)
		}
	}
	card := []byte(`{"name":"Pilot"}`)
	req.BookIDs = []string{"selected"}
	if _, _, err := draftPackParts(card, req, nil); err != errPackInvalid {
		t.Fatal("missing selection was silently dropped", err)
	}
	for _, book := range []string{`null`, `{"entries":[false]}`, `{"entries":{"key":null}}`, `{"entries":{}}{}`,
		`{"format":"dshgo-lorebook","version":2,"book":{"entries":{}}}`, `{"format":"dshgo-lorebook","version":1}`, "\xff"} {
		if _, _, err := draftPackParts(card, req, [][]byte{[]byte(book)}); err != errBook {
			t.Fatal("invalid selected book accepted", err)
		}
	}
}

func TestPackDraftPartsEntryIdentity(t *testing.T) {
	// Both readers use JavaScript numeric ID equality. The string form stays
	// distinct, and even the shadowed row must survive in the selected book.
	const source = `{"entries":[{"id":9007199254740992},{"id":9007199254740993},{"id":"9007199254740993"}]}`
	raw, entries, err := draftPackBook([]byte(source))
	want := storyJSON([]byte(`[
		{"localId":"entry-9007199254740992","pointer":"/entries/1"},
		{"localId":"entry-9007199254740993","pointer":"/entries/2"}
	]`))
	if err != nil || string(raw) != source || !reflect.DeepEqual(entries, want) {
		t.Fatal("entry mappings disagree with the runtime or lost original integers", err)
	}
}
