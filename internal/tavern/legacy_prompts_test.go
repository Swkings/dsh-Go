package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func legacyPromptFixture(t *testing.T) string {
	t.Helper()
	source := legacyV5(t)
	fixtureFile(t, filepath.Join(source, "settings.json"), []byte(`{"settings":{
		"userName":"Legacy","persona":"fallback {{user}}",
		"preset":{"main_prompt":"global inline","custom_url":"not-to-copy","extensions":{"js":"not-to-copy"}}
	}}`))
	fixtureFile(t, filepath.Join(source, personaIndex), []byte(`{"version":1,"defaultPersonaId":"one","personas":[
		{"id":"one","name":"Default","description":"Default {{user}}","avatarPath":"not-to-copy"},
		{"id":"two","name":"Bound","description":"Bound {{user}}","descriptionPosition":1,"foreign":"not-to-copy"}
	]}`))
	fixtureSQL(t, source, `
	INSERT INTO presets(id,name,source_text,raw_json,created_at,updated_at)
	VALUES('one','One','not-to-copy','{"main_prompt":"library default","proxy_password":"not-to-copy"}',1,1),
	  ('two','Two','not-to-copy','{"main_prompt":"library bound {{user}}","custom_include_headers":"not-to-copy","extensions":{"scripts":"not-to-copy"}}',1,1);
	UPDATE preset_preferences SET default_preset_id='one';
	UPDATE chats SET persona_id='two',preset_id='two',settings='{"preset":{"main_prompt":"shadowed"},"userName":"Start"}';
	INSERT INTO chats(id,character_id,title,created_at,updated_at,metadata,settings,persona_id,preset_id)
	VALUES ('default','card','Default',1,2,'{}','{}','gone','gone'),
	  ('inline','card','Other',1,2,'{}','{"preset":{"main_prompt":"inline","custom_url":"not-to-copy"}}',NULL,'gone'),
	  ('null','card','Empty',1,2,'{}','{"preset":null}',NULL,NULL);
	`)
	return source
}

func TestLegacyPrompts(t *testing.T) {
	for _, backup := range []bool{false, true} {
		source := legacyPromptFixture(t)
		if backup {
			source = zipFixture(t, source, false)
		}
		lib := Library{dir: t.TempDir()}
		p, err := lib.Preview(t.Context(), source)
		if err != nil || p.Presets != 4 || p.Personas != 2 || p.Chats != 4 {
			t.Fatal(p, err)
		}
		if err = lib.Confirm(t.Context(), p.ID); err != nil {
			t.Fatal(err)
		}
		if err := filepath.WalkDir(lib.dir, func(path string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			b, err := os.ReadFile(path)
			if bytes.Contains(b, []byte("not-to-copy")) || bytes.Contains(b, []byte("shadowed")) {
				t.Error("unapproved field staged in", e.Name())
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		card := legacyID("card", "card")
		get := func(id string) PromptSettings {
			t.Helper()
			view, err := lib.Prompts(card, legacyID("chat", id))
			if err != nil {
				t.Fatal(err)
			}
			return view
		}
		story := get("story")
		if story.User != "Bound" || story.Choice.Persona.DescriptionPosition != 0 || story.Choice.PresetID != legacyID("preset", "two") || len(story.Presets) != 4 || len(story.Personas) != 2 {
			t.Fatal("chat override", story)
		}
		if v := get("default"); v.Choice.PresetID != legacyID("preset", "one") || v.User != "Default" {
			t.Fatal("missing id fallback", v)
		}
		if v := get("inline"); v.Choice.PresetID != legacyID("chat-preset", "inline") || v.User != "Default" {
			t.Fatal("inline priority", v)
		}
		if v := get("null"); v.Choice.PresetID != "" {
			t.Fatal("explicit null did not clear preset")
		}
		newChat, err := lib.New(card, "Other", "")
		if err != nil {
			t.Fatal(err)
		}
		if v, err := lib.Prompts(card, newChat.ID); err != nil || v.Choice != (PromptChoice{}) || v.User != "Other" {
			t.Fatal("legacy globals affected new chat", v, err)
		}
		id := legacyID("chat", "story")
		if v, err := lib.SetPrompts(card, id, PromptChoice{Persona: story.Personas[0]}); err != nil || v.User != story.Personas[0].Name || v.Choice.Persona.ID == "" {
			t.Fatal("rebind", v, err)
		}
		if v, err := lib.SetPrompts(card, id, PromptChoice{}); err != nil || v.User != "Start" {
			t.Fatal("restore original", v, err)
		}
		p, err = lib.Preview(t.Context(), source)
		if err != nil || p.Presets+p.Personas+p.Chats+p.Books+p.Cards != 0 || p.Skipped != 12 {
			t.Fatal("duplicate import", p, err)
		}
		if err = lib.Confirm(t.Context(), p.ID); err != nil || get("story").User != "Start" {
			t.Fatal("reimport overwrote changes", err)
		}
	}
}

func TestLegacyInlineSettingsScope(t *testing.T) {
	source := legacyV5(t)
	fixtureFile(t, filepath.Join(source, "settings.json"), []byte(`{"settings":{
		"userName":"Guest","persona":"inherited","personaInPrompt":false,
		"preset":{"main_prompt":"legacy inline {{user}}"}
	}}`))
	fixtureSQL(t, source, `
	UPDATE chats SET settings='{"persona":"local","personaInPrompt":true}';
	INSERT INTO chats(id,character_id,title,created_at,updated_at,metadata,settings)
	VALUES('others','card','other',1,2,'{}','{}');
	`)
	lib := Library{dir: t.TempDir()}
	p, err := lib.Preview(t.Context(), source)
	if err != nil || p.Presets != 1 || p.Personas != 0 {
		t.Fatal(p, err)
	}
	if err = lib.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	card := legacyID("card", "card")
	for _, id := range []string{"story", "others"} {
		view, err := lib.Prompts(card, legacyID("chat", id))
		if err != nil || view.User != "Guest" || view.Choice.PresetID == "" || !strings.Contains(view.Presets[0].Preview, "legacy inline") {
			t.Fatal(view, err)
		}
		if id == "story" && view.Choice.Persona != (Persona{Description: "local"}) {
			t.Fatal(view)
		}
		if id == "others" && view.Choice.Persona != (Persona{Description: "inherited", DescriptionPosition: 9}) {
			t.Fatal(view)
		}
	}
}

func TestLegacyProfileChangeAndDamage(t *testing.T) {
	source := legacyPromptFixture(t)
	lib := Library{dir: t.TempDir()}
	p, err := lib.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(source, personaIndex)
	fixtureFile(t, path, []byte(`{"version":1,"personas":[]}`))
	if err = lib.Confirm(t.Context(), p.ID); !errors.Is(err, errStale) {
		t.Fatal(err)
	}
	for _, entry := range []string{`{"version":1,"personas":[{"id":"a"}]}`, `{"version":1,"personas":[],"defaultPersonaId":"bad"}`, `{"version":1,"personas":[{"id":"x","name":"one"},{"id":"x","name":"two"}]}`} {
		fixtureFile(t, path, []byte(entry))
		if _, err = lib.Preview(t.Context(), source); !errors.Is(err, errBackup) {
			t.Fatal("corrupt profile accepted", err)
		}
	}
	if entries, err := os.ReadDir(lib.dir); err != nil || len(entries) != 0 {
		t.Fatal("partial import", err)
	}
}
