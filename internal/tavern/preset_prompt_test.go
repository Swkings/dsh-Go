package tavern

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestPresetDepthAndBudget(t *testing.T) {
	// prompt_assembler_test.dart: reverse-history roles and fractional
	// priority are sorted within one depth, sharing order 100 with WI.
	history := []Message{{"user", "OLD"}, {"assistant", "NEW"}}
	slots := []promptSlot{
		{Depth: 1, Role: "system", Content: "high", Order: 100.5},
		{Depth: 1, Role: "system", Content: "system", Order: 100},
		{Depth: 1, Role: "user", Content: "user", Order: 100},
		{Depth: 1, Role: "assistant", Content: "assistant", Order: 100},
		{Depth: 1, Role: "user", Content: "low", Order: 50},
		{Depth: 1, Role: "system", Content: "EXT", Order: 100},
	}
	want := []Message{{"user", "OLD"}, {"user", "low"}, {"assistant", "assistant"}, {"user", "user"}, {"system", "system\nEXT"}, {"system", "high"}, {"assistant", "NEW"}}
	if got, literal := injectDepth(history, slots); !slices.Equal(got, want) || len(literal) != 0 {
		t.Fatal(got, literal)
	}
	m := newMacros(macroCard{}, "User")
	p := promptPreset{
		Context: 3 + promptCost(Message{"system", "fixed"}) + promptCost(history[1]),
		Slots:   []promptSlot{{ID: "main", Role: "system", Content: "fixed", Depth: -1}, {ID: "chatHistory", Depth: -1}},
	}
	m.preset = &p
	chat := Chat{Messages: history}
	got, err := m.assemble(chat, worldInput{}, worldSections{})
	if err != nil || !slices.Equal(got, []Message{{"system", "fixed"}, history[1]}) {
		t.Fatal(got, err)
	}
	// Dart addHistory drops the first over-budget row and its entire older
	// tail, even when that first row is the newest user input itself.
	chat.Messages = []Message{{"user", "x"}, {"user", strings.Repeat("长", p.Context)}}
	got, err = m.assemble(chat, worldInput{}, worldSections{})
	if err != nil || !slices.Equal(got, []Message{{"system", "fixed"}}) {
		t.Fatal("non-contiguous history retained", got, err)
	}
	p.Context = 3
	if _, err = m.assemble(chat, worldInput{}, worldSections{}); !errors.Is(err, errPromptBudget) {
		t.Fatal("mandatory prompt silently discarded", err)
	}
}

func TestPresetMarkersAndOrder(t *testing.T) {
	raw := []byte(`{"prompts":[{"identifier":"odd","role":7,"content":false}],
		"main_prompt":"override","wi_format":"W({0})",
		"prompt_order":[{"character_id":100000,"order":[{"identifier":"chatHistory","enabled":true}]}]}`)
	if _, err := parsePreset("bad", raw, false); !errors.Is(err, errPreset) {
		t.Fatal("strict codec", err)
	}
	p, err := parsePreset(`C:\presets\鲸.dsh-preset.json`, raw, true)
	if err != nil || p.Name != "鲸" || p.Slots[0].ID != "main" || p.Slots[0].Content != "override" {
		t.Fatal(p, err)
	}
	m := newMacros(macroCard{}, "Guest")
	m.injectPersona = true
	m.persona = "Profile {{user}}"
	sections := worldSections{}
	sections.positions[0] = []string{"a", "b"}
	m.preset = &p
	got, err := m.assemble(Chat{}, worldInput{CharacterDescription: "character"}, sections)
	want := []Message{{"system", "override"}, {"system", "W(a\nb)"}, {"system", "Profile Guest"}, {"system", "character"}, {"system", "[Start a new Chat]"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	p, err = parsePreset("explicit", []byte(`{"squash_system_messages":true,"main_prompt":"hidden","prompt_order":[
		{"character_id":"100001","order":[{"identifier":"main","enabled":false},{"identifier":"personaDescription","enabled":false}]},
		{"character_id":100001,"order":[{"identifier":"main","enabled":true}]}
	]}`), false)
	if err != nil {
		t.Fatal(err)
	}
	m.System = "not enabled"
	got, err = m.assemble(Chat{}, worldInput{CharacterDescription: "character"}, sections)
	if err != nil || !slices.Equal(got, []Message{{"system", "a\nb\ncharacter"}}) || strings.Contains(p.preview("x").Preview, "hidden") {
		t.Fatal(got, err)
	}
}

func TestPersonaWorldScanSeparateFromMarker(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"spec":"chara_card_v3","data":{"name":"Bird","character_book":{"entries":[
		{"keys":["navigator"],"enabled":true,"content":"PORT {{user}}","extensions":{"match_persona_description":true}}
	]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "Original", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := lib.ImportPreset("W", []byte(`{"main_prompt":"Hello {{user}}","wi_format":"W:{0}"}`))
	if err != nil {
		t.Fatal(err)
	}
	choice := PromptChoice{PresetID: p.ID, Persona: Persona{Name: "Pilot", Description: "navigator", DescriptionPosition: 9}}
	if _, err = lib.SetPrompts(card.ID, chat.ID, choice); err != nil {
		t.Fatal(err)
	}
	model, requests := promptModel(t)
	if _, err = lib.Generate(t.Context(), card.ID, chat.ID, "hi", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	got := <-requests
	if !slices.Contains(got, Message{"system", "W:PORT Pilot"}) || strings.Contains(string(encoded(got)), "navigator") {
		t.Fatal(got)
	}
	choice.PresetID = ""
	choice.Persona.DescriptionPosition = 0
	if _, err = lib.SetPrompts(card.ID, chat.ID, choice); err != nil {
		t.Fatal(err)
	}
	if _, err = lib.Generate(t.Context(), card.ID, chat.ID, "{{persona}}", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	got = <-requests
	if !strings.Contains(got[0].Content, "navigator") || got[len(got)-1] != (Message{"user", "navigator"}) {
		t.Fatal(got)
	}
}
