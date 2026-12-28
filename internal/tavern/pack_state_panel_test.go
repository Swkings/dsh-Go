package tavern

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestPackStatePanelHints(t *testing.T) {
	const schema = `{"type":"object","properties":{
		"cargo":{"type":"integer","default":1,"x-dsh-show":"bar","minimum":-2.5,"maximum":9007199254740993},
		"route":{"type":"string","default":"sea","x-dsh-show":{"annotation":"unpublished"}},
		"flags":{"type":"array","x-dsh-show":"tags","items":{"type":"string","x-dsh-show":"unpublished-widget"}}
	}}`
	const manifest = `{"formatVersion":1,"packId":"hints","packVersion":"1","schemaPatches":[{"path":"","node":` + schema + `}]}`
	l, card, _ := directorLibrary(t, directorCardJSON, "")
	pack, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, manifest}))
	if err != nil {
		t.Fatal(err)
	}
	addBound(t, l, PackTarget{Kind: "character", CardID: card}, pack.Version)
	chat, err := l.New(card, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	panel := stateRead(t, l, card, chat.ID)
	want := storyJSON([]byte(`{"properties":{
		"cargo":{"x-dsh-show":"bar","minimum":-2.5,"maximum":9007199254740993},
		"route":{},"flags":{"x-dsh-show":"tags","items":{}}
	}}`))
	if !panel.Writable || !bytes.Equal(encoded(panel.Schema), encoded(want)) ||
		bytes.Contains(encoded(panel), []byte("unpublished")) {
		t.Error("state panel did not isolate display hints")
	}
	path, _ := l.path(card, chat.ID)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, ok := doc.savedPackState(doc.leaf())
	if !ok || cfg == nil || !bytes.Equal(encoded(cfg.definition()["schema"]), encoded(storyJSON([]byte(schema)))) {
		t.Fatal("display filtering changed the private declaration")
	}
}

func TestPackStatePanelHintTypes(t *testing.T) {
	for _, hint := range []string{"bar", "number", "tags", "inventory", "list", "line"} {
		raw := storyObject{"x-dsh-show": hint, "minimum": -1, "maximum": json.Number("1.2")}
		if !bytes.Equal(encoded(packSchemaHints(raw)), encoded(raw)) {
			t.Fatal("lost a known hint", hint)
		}
	}
	for _, invalid := range []any{nil, true, "unpublished", []any{1}, storyObject{"private": true}, json.Number("1e400")} {
		raw := storyObject{"x-dsh-show": invalid, "minimum": invalid, "maximum": invalid}
		if len(packSchemaHints(raw)) != 0 {
			t.Fatal("unexpected display metadata")
		}
	}
}

func TestPackStatePanelUnavailable(t *testing.T) {
	const history = "{}\n" + `{"mes":"imported","extra":{"dshgo":{"stateIssues":[{"code":"value_type","message":"private-issue"}],"stateEffects":[{"type":"notice","text":"private-effect"}],"stateChanges":[{"path":"/cargo","old":"private-value"}]}}}`
	l, card, chat := directorLibrary(t, directorCardJSON, history)
	incomplete := directorEveryPack(t, l, "missing-schema", `{"state":{"summary":"cargo"}}`)
	addBound(t, l, PackTarget{Kind: "character", CardID: card}, incomplete)
	panel := stateRead(t, l, card, chat)
	if panel.Writable || len(panel.Changes)+len(panel.Effects) != 0 || bytes.Contains(encoded(panel), []byte("private-")) ||
		len(panel.Issues) != 1 || panel.Issues[0]["code"] != "gameplay_state_unavailable" {
		t.Error("restricted state exposed saved details")
	}
	empty, err := l.New(card, "Guest", "{}")
	if err != nil {
		t.Fatal(err)
	}
	panel = stateRead(t, l, card, empty.ID)
	if len(panel.Issues) != 2 || panel.Issues[0]["code"] != "empty-path" || panel.Issues[1]["code"] != "gameplay_state_unavailable" {
		t.Error("lost an admission diagnostic")
	}
	// A valid new definition does not establish ownership of a previous
	// notice when the imported message has no saved state to adopt.
	const manifest = `{"formatVersion":1,"packId":"schema","packVersion":"1","schemaPatches":[{"path":"","node":{"type":"object"}}]}`
	valid, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, manifest}))
	if err != nil {
		t.Fatal(err)
	}
	addBound(t, l, PackTarget{Kind: "character", CardID: card}, valid.Version)
	panel = stateRead(t, l, card, chat)
	if panel.Writable || panel.Schema == nil || bytes.Contains(encoded(panel), []byte("private-")) {
		t.Error("declined adoption exposed an unrelated message notice")
	}
}
