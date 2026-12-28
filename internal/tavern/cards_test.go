package tavern

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestCardV3ExactProjection(t *testing.T) {
	const envelope = `{"spec":"chara_card_v3","spec_version":"3.0",
		"data":{"name":"Selected","Name":"Other","first_mes":"Welcome","First_Mes":"Wrong",
			"system_prompt":"System","System_Prompt":"Wrong","alternate_greetings":["Hi"],"Alternate_Greetings":["Wrong"],
			"creator_notes":"Notes","Creator_Notes":"Wrong","character_version":"2","Character_Version":"1",
			"character_book":{"name":"Selected book","entries":{}},"Character_Book":{"name":"Wrong"},
			"extensions":{"talkativeness":0.7,"Talkativeness":0.3,
				"depth_prompt":{"prompt":"Depth","Prompt":"Wrong"},"Depth_Prompt":{"prompt":"Wrong"},
				"regex_scripts":[{"findRegex":"selected","replaceString":""}],"Regex_Scripts":[]},
			"Extensions":{"talkativeness":0.2},"foreign":9007199254740993},
		"Data":{"name":"Alternate","first_mes":"Other greeting","character_book":{"name":"Alternate book"}}}`
	raw := []byte("\ufeff" + envelope + "\r\n")
	l := &Library{dir: t.TempDir()}
	archive := packCodecZIP(t, packCodecFile{packRoot,
		`{"formatVersion":1,"packId":"port","packVersion":"1","resources":[{"kind":"castCard","localId":"c","path":"c.json"}]}`},
		packCodecFile{"c.json", string(raw)})
	saved, err := l.ImportPack(t.Context(), archive)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := l.ImportPackCast(saved.Version.Ref, "c", saved.Version.Availability.DomainID, "select")
	if err != nil {
		t.Fatal(err)
	}
	id := mapping.CharacterID
	check := func(name, greeting string) Card {
		t.Helper()
		card, err := l.macroCard(id)
		if err != nil || card.Name != name || card.Greeting != greeting || card.System != "System" ||
			len(card.Alternates) != 1 || card.Alternates[0] != "Hi" || card.Talkativeness != 0.7 ||
			card.notes != "Notes" || card.version != "2" || card.depth != "Depth" ||
			len(card.rules) != 1 || card.rules[0].Pattern != "selected" {
			t.Fatal("incorrect card projection", card, err)
		}
		book, err := l.ExportBook(id, embeddedBook)
		if err != nil || !bytes.Contains(book, []byte("Selected book")) {
			t.Fatal("wrong embedded book", string(book), err)
		}
		return card.Card
	}
	card := check("Selected", "Welcome")
	card.Name, card.Greeting = "Edited", "New greeting"
	if err = l.UpdateCard(card); err != nil {
		t.Fatal(err)
	}
	l = &Library{dir: l.dir}
	check("Edited", "New greeting")
	if original, _, err := l.ExportCard(id, true); err != nil || !bytes.Equal(original, raw) {
		t.Fatal("original envelope changed", err)
	}
	current, _, err := l.ExportCard(id, false)
	var outer, data fields
	if err != nil || json.Unmarshal(current, &outer) != nil || json.Unmarshal(outer["data"], &data) != nil ||
		string(data["Name"]) != `"Other"` || string(data["First_Mes"]) != `"Wrong"` || string(data["foreign"]) != "9007199254740993" ||
		!bytes.Contains(outer["Data"], []byte("Alternate book")) || !bytes.Contains(data["extensions"], []byte("Regex_Scripts")) {
		t.Fatal("editing lost foreign fields", err)
	}
}

func TestCardV3ExactKeys(t *testing.T) {
	for _, raw := range []string{
		`{"spec":"chara_card_v3","Data":{"name":"wrong"}}`,
		`{"spec":"chara_card_v3","data":{"Name":"wrong"}}`,
	} {
		if _, err := decodeCard("", []byte(raw)); err != errCard {
			t.Fatal("missing required CCv3 field", err)
		}
	}
	for _, raw := range []string{
		`{"spec":"chara_card_v3","Spec":"unknown","data":{"name":"ok"}}`,
		`{"spec":"chara_card_v2","Data":{"Name":"ok"}}`,
		`{"Name":"ok"}`,
	} {
		if card, err := decodeCard("", []byte(raw)); err != nil || card.Name != "ok" {
			t.Fatal("envelope selection", card, err)
		}
	}
}
