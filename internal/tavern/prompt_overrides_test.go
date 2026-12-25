package tavern

import (
	"reflect"
	"testing"
)

func TestPromptOverrides(t *testing.T) {
	lib, card, c := searchChat(t, `{"user_name":"Pilot"}`)
	p, err := lib.ImportPreset("voyage", []byte(`{"temperature":0.8,"openai_max_tokens":600}`))
	if err != nil {
		t.Fatal(err)
	}
	settings := GenerationParams{Temperature: new(0.0), Context: new(8000)}
	out, err := lib.SetPrompts(card, c.ID, PromptChoice{PresetID: p.ID, Overrides: &settings})
	if err != nil || !reflect.DeepEqual(out.Choice.Overrides, &settings) || *out.Effective.Temperature != 0 || *out.Effective.Response != 600 || *out.Effective.Context != 8000 {
		t.Fatal(out, err)
	}

	// A previous-generation UI only submits the persona and preset.
	fresh := Library{dir: lib.dir}
	out, err = fresh.SetPrompts(card, c.ID, PromptChoice{Persona: Persona{Name: "Captain"}})
	if err != nil || !reflect.DeepEqual(out.Choice.Overrides, &settings) || *out.Effective.Response != 300 {
		t.Fatal(out, err)
	}
	for _, bad := range []GenerationParams{{Context: new(0)}, {Response: new(-2)}} {
		if _, err := lib.SetPrompts(card, c.ID, PromptChoice{Overrides: &bad}); err == nil || err.Error() != "tavern/invalid-parameters" {
			t.Fatal(err)
		}
	}
	read, err := lib.Prompts(card, c.ID)
	if err != nil || read.User != "Captain" || !reflect.DeepEqual(read.Choice.Overrides, &settings) {
		t.Fatal(read, err)
	}
	if _, err = lib.SetPrompts(card, c.ID, PromptChoice{Overrides: &GenerationParams{}}); err != nil {
		t.Fatal(err)
	}
	read, err = fresh.Prompts(card, c.ID)
	if err != nil || read.Choice.Overrides != nil || read.Effective != (GenerationParams{}) {
		t.Fatal(read, err)
	}
}
