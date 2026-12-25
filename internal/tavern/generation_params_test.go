package tavern

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestGenerationParamsPresetProjection(t *testing.T) {
	raw, err := os.ReadFile(fixtureDir + "st-preset-native-smoke.json")
	var examples []struct{ Preset json.RawMessage }
	if err != nil || json.Unmarshal(raw, &examples) != nil || len(examples) != 1 {
		t.Fatal("preset fixture", err)
	}
	lib := Library{dir: t.TempDir()}
	imported, err := lib.ImportPreset("native.json", examples[0].Preset)
	if err != nil {
		t.Fatal(err)
	}
	p, err := lib.readPreset(imported.ID)
	want := GenerationParams{
		Temperature: new(0.37), TopP: new(1.0), FrequencyPenalty: new(0.0), PresencePenalty: new(0.0),
		Context: new(32768), Response: new(256),
	}
	if err != nil || !reflect.DeepEqual(p.Params, want) || p.Context != 32768 || p.Response != 256 {
		t.Fatal("stored preset", p, err)
	}
	enhanced, err := parsePreset("enhanced", []byte(`{
		"format":"dsh-preset-enhance","version":1,"temperature":0.9,
		"preset":{"format":"sillytavern","data":{
			"temperature":false,"top_p":" 0.2 ","presence_penalty":true,"frequency_penalty":null,
			"openai_max_context":"0x800","openai_max_tokens":"77",
			"provider":"discard","custom_url":"discard","extensions":{"scripts":"discard"}
		}}}`), false)
	const allowed = `{"temperature":0,"top_p":0.2,"presence_penalty":1,"frequency_penalty":0,"openai_max_context":2048,"openai_max_tokens":77}`
	if err != nil || string(encoded(enhanced.Params)) != allowed || bytes.Contains(encoded(enhanced), []byte("discard")) {
		t.Fatal("unsafe projection", string(encoded(enhanced.Params)), err)
	}
	invalid, err := parsePreset("invalid", []byte(`{
		"temperature":"NaN","TOP_P":0.8,"frequency_penalty":"Infinity",
		"openai_max_context":"1e32","openai_max_tokens":"bad"
	}`), true)
	if err != nil || invalid.Params != (GenerationParams{}) || invalid.Context != macroContextTokens || invalid.Response != macroResponseTokens {
		t.Fatal("invalid numbers must not replace default budgets", invalid, err)
	}
}

func TestGenerationParamsLegacyOverrides(t *testing.T) {
	source := legacyPromptFixture(t)
	fixtureFile(t, filepath.Join(source, "settings.json"), []byte(`{"version":1,"settings":{"presetOverrides":{
		"temperature":0.4,"top_p":0.8,"frequency_penalty":0.5,"openai_max_tokens":200,
		"provider":"discard","custom_include_headers":"discard","extensions":{"scripts":"discard"}
	}}}`))
	fixtureSQL(t, source, `
		UPDATE presets SET raw_json='{"temperature":0.2,"presence_penalty":-0.3,"openai_max_tokens":900,"custom_url":"discard"}' WHERE id='two';
		UPDATE chats SET settings='{"presetOverrides":{"temperature":0,"frequency_penalty":null,
			"openai_max_context":"2048","openai_max_tokens":"77","model":"discard","main_prompt":"discard"}}' WHERE id='story';
		UPDATE chats SET settings='{"presetOverrides":{},"preset":{"temperature":0.1}}' WHERE id='inline';
		UPDATE chats SET settings='{"presetOverrides":null}' WHERE id='null';`)
	lib := Library{dir: t.TempDir()}
	preview, err := lib.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	card := legacyID("card", "card")
	header := func(id string) node {
		t.Helper()
		path := filepath.Join(lib.dir, card, legacyID("chat", id))
		tree, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(encoded(tree), []byte("discard")) {
			t.Fatal("unapproved override in chat", id)
		}
		return tree[0]
	}
	global := GenerationParams{Temperature: new(0.4), TopP: new(0.8), FrequencyPenalty: new(0.5), Response: new(200)}
	for _, id := range []string{"default", "inline"} {
		if got := header(id).Overrides; !reflect.DeepEqual(got, global) {
			t.Fatal(id, string(encoded(got)))
		}
	}
	if header("null").Overrides != (GenerationParams{}) {
		t.Fatal("explicit null must mask global overrides")
	}
	story := header("story")
	p, err := lib.readPreset(story.Prompts.PresetID)
	if err != nil || bytes.Contains(encoded(p), []byte("discard")) || *p.Params.Temperature != 0.2 || *p.Params.Response != 900 {
		t.Fatal("overrides leaked into named preset", err)
	}
	want := GenerationParams{Temperature: new(0.0), TopP: new(0.8), PresencePenalty: new(-0.3), FrequencyPenalty: new(0.0),
		Context: new(2048), Response: new(77)}
	if got := p.Params.overlay(story.Overrides); !reflect.DeepEqual(got, want) {
		t.Fatal("preset/global/chat precedence", string(encoded(got)))
	}
	fresh, err := lib.New(card, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := readTree(filepath.Join(lib.dir, card, fresh.ID))
	if err != nil || tree[0].Overrides != (GenerationParams{}) || bytes.Contains(encoded(tree), []byte(`"Overrides"`)) {
		t.Fatal("legacy overrides reached a new chat", err)
	}
}
