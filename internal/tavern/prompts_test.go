package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func promptModel(t *testing.T) (Channel, <-chan []Message) {
	t.Helper()
	prompts := make(chan []Message, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages []Message
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "local" || r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "" {
			t.Error("invalid provider request")
			w.WriteHeader(400)
			return
		}
		prompts <- req.Messages
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"next"}}]}`)
	}))
	t.Cleanup(server.Close)
	return Channel{Endpoint: server.URL, Model: "local"}, prompts
}

// The Dart fixtures exercise two PromptManager groups, an absolute entry
// and mutually exclusive tails. Disabled prompts cannot write variables.
func TestOrdinaryPresetFixture(t *testing.T) {
	var examples []struct {
		ID, Name     string
		Preset, Card json.RawMessage
		Messages     []struct{ Name, Mes string }
	}
	raw, err := os.ReadFile(fixtureDir + "st-ordinary-presets.json")
	if err != nil || json.Unmarshal(raw, &examples) != nil || len(examples) != 2 {
		t.Fatal("fixture", err)
	}
	for _, ex := range examples {
		t.Run(ex.ID, func(t *testing.T) {
			lib := Library{dir: t.TempDir()}
			card, err := lib.Import(ex.Card)
			if err != nil {
				t.Fatal(err)
			}
			preset, err := lib.ImportPreset(ex.Name, ex.Preset)
			if err != nil {
				t.Fatal(err)
			}
			chat, err := lib.New(card.ID, ex.Messages[1].Name, "")
			if err != nil {
				t.Fatal(err)
			}
			if view, err := lib.Prompts(card.ID, chat.ID); err != nil || view.Choice.PresetID != "" || !slices.Equal(view.Presets, []Preset{preset}) {
				t.Fatal("import changed defaults", err)
			}
			if _, err = lib.SetPrompts(card.ID, chat.ID, PromptChoice{PresetID: preset.ID}); err != nil {
				t.Fatal(err)
			}
			channel, requests := promptModel(t)
			_, err = lib.Generate(t.Context(), card.ID, chat.ID, ex.Messages[1].Mes, channel, Channel{}, func(string) {})
			if err != nil {
				t.Fatal(err)
			}
			got := <-requests
			tail, disabled := "DESK-TAIL-A", "DESK-TAIL-B"
			if ex.ID == "22-ordinary-off" {
				tail, disabled = disabled, tail
			}
			if !strings.HasPrefix(got[0].Content, "DESK-MAIN") || !strings.HasPrefix(got[len(got)-1].Content, tail) || strings.Contains(preset.Preview, disabled) || strings.Contains(preset.Preview, "deepseek") {
				t.Fatal(got, preset.Preview)
			}
			if strings.Contains(preset.Preview, "DESK-GUIDANCE") != (ex.ID == "21-ordinary-on") {
				t.Error("disabled guidance in preview")
			}
			global, err := lib.globalVars()
			active := ex.ID == "21-ordinary-on"
			if err != nil || (global.get("deskFlag") == "active") != active ||
				(savedLocal(t, &lib, card.ID, chat.ID).get("deskMode") == "active") != active ||
				strings.Contains(string(encoded(got)), "setvar::") {
				t.Fatal("prompt variable side effects", err)
			}
			if !slices.Equal(got[len(got)-5:len(got)-1], []Message{
				{"system", "[Start a new Chat]"}, {"assistant", ex.Messages[0].Mes},
				{"system", "DESK-DEPTH: Check the latest visitor request."}, {"user", ex.Messages[1].Mes},
			}) {
				t.Fatal("unexpected history ordering", got)
			}
		})
	}
}

func TestPromptPersonaAndRegeneration(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"name":"Guide","first_mes":"Hello {{user}}","system_prompt":"Role {{original}}","post_history_instructions":"After {{original}}","description":"a {{char}}","personality":"warm","scenario":"port"}`))
	if err != nil {
		t.Fatal(err)
	}
	preset, err := lib.ImportPreset("file.json", []byte("\ufeff"+`{
		"format":"dsh-preset-enhance","version":1,"metadata":{"name":"Wrapped"},
		"preset":{"format":"sillytavern","data":{
			"main_prompt":"for {{user}} at {{maxPrompt}}",
			"openai_max_context":8192,"openai_max_tokens":192,
			"custom_url":"not-to-copy","proxy_password":"not-to-copy","extensions":{"js":"not-to-copy"},
			"new_chat_prompt":"","personality_format":"P={{personality}}","scenario_format":"S={{scenario}}",
			"prompts":[
				{"identifier":"main","content":"ignored"},
				{"identifier":"jailbreak","content":"tail","forbid_overrides":true},
				{"identifier":"retry","role":"model","content":"retry only","system_prompt":false,"injection_trigger":["regenerate"]}
			],"prompt_order":[{"character_id":"100001","order":[
				{"identifier":"main","enabled":true},{"identifier":"personaDescription","enabled":true},
				{"identifier":"charDescription","enabled":true},{"identifier":"charPersonality","enabled":true},
				{"identifier":"scenario","enabled":true},{"identifier":"chatHistory","enabled":true},
				{"identifier":"jailbreak","enabled":true},{"identifier":"retry","enabled":true}
			]}]
		}}
	}`))
	if err != nil || preset.Name != "Wrapped" {
		t.Fatal(preset, err)
	}
	raw, err := os.ReadFile(filepath.Join(lib.dir, "presets", preset.ID+".json"))
	if err != nil || bytes.Contains(raw, []byte("not-to-copy")) || strings.Contains(preset.Preview, "ignored") {
		t.Fatal("non-prompt metadata persisted", err)
	}
	chat, err := lib.New(card.ID, "Original", "")
	if err != nil {
		t.Fatal(err)
	}
	original, _ := lib.Original(card.ID, chat.ID)
	profile := Persona{Name: "First", Description: "  Profile {{user}}  ", DescriptionPosition: 1}
	view, err := lib.SetPrompts(card.ID, chat.ID, PromptChoice{PresetID: preset.ID, Persona: profile})
	if err != nil || view.User != "First" || view.Choice.Persona.DescriptionPosition != 0 {
		t.Fatal(view, err)
	}
	fresh := Library{dir: lib.dir}
	if loaded, err := fresh.Open(card.ID, chat.ID); err != nil || loaded.User != "First" {
		t.Fatal(loaded, err)
	}
	model, requests := promptModel(t)
	out, err := fresh.Generate(t.Context(), card.ID, chat.ID, "{{user}} speaks", model, Channel{}, func(string) {})
	if err != nil || out.User != "First" {
		t.Fatal(out, err)
	}
	want := []Message{{"system", "Role for First at 8000"}, {"system", "  Profile First  "}, {"system", "a Guide"}, {"system", "P=warm"}, {"system", "S=port"}, {"assistant", "Hello Original"}, {"user", "First speaks"}, {"system", "tail"}}
	if got := <-requests; !slices.Equal(got, want) {
		t.Fatal("wrong expanded preset", got)
	}
	choice := view.Choice
	choice.Persona.Name = "Second"
	for _, position := range []int{2, 3, 4, 9} {
		choice.Persona.DescriptionPosition = position
		if _, err = fresh.SetPrompts(card.ID, chat.ID, choice); err != nil {
			t.Fatal(err)
		}
		out, err = fresh.Regenerate(t.Context(), card.ID, chat.ID, out.Branches[2].Node, model, Channel{}, func(string) {})
		if err != nil || out.User != "Second" {
			t.Fatal(out, err)
		}
		got := <-requests
		if got[0].Content != "Role for Second at 8000" || got[len(got)-1] != (Message{"assistant", "retry only"}) || strings.Contains(string(encoded(got)), "Profile") {
			t.Fatal(position, got)
		}
	}
	if changed, err := fresh.Change(card.ID, chat.ID, out.Branches[2].Node, "select", ""); err != nil || changed.User != "Second" {
		t.Fatal(changed, err)
	}
	if names := speakers(out); !slices.Equal(names, []string{"Guide", "First", "Guide"}) {
		t.Fatal("regeneration relabelled a speaker", names)
	}
	out, err = fresh.Generate(t.Context(), card.ID, chat.ID, "new turn", model, Channel{}, func(string) {})
	if err != nil || !slices.Equal(speakers(out), []string{"Guide", "First", "Guide", "Second", "Guide"}) {
		t.Fatal("persona change relabelled earlier messages", speakers(out), err)
	}
	<-requests
	exported, err := fresh.Export(card.ID, chat.ID)
	if err != nil || !bytes.Contains(exported, []byte(`"name":"First"`)) {
		t.Fatal("historical speaker changed", err)
	}
	if after, err := fresh.Original(card.ID, chat.ID); err != nil || !bytes.Equal(after, original) {
		t.Fatal("original JSONL changed", err)
	}
	if v, err := fresh.SetPrompts(card.ID, chat.ID, PromptChoice{}); err != nil || v.User != "Original" {
		t.Fatal(v, err)
	}
	if reopened, err := fresh.Open(card.ID, chat.ID); err != nil || reopened.User != "Original" || !slices.Equal(speakers(reopened), speakers(out)) {
		t.Fatal("speaker identity after reset", speakers(reopened), err)
	}
}

func TestPromptSelectionValidation(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	for _, raw := range []string{"{", "[]", `{"prompts":null}`, `{"prompts":[{"identifier":"dup"},{"identifier":"dup"}]}`, `{"prompts":[{"identifier":"x","role":"tool"}]}`, `{"prompts":[{"identifier":"x","injection_depth":-1}]}`, `{"format":"dsh-preset-enhance","version":2}`, `{"prompt_order":[{"order":[{"identifier":"x"},{"identifier":"x"}]}]}`} {
		if _, err := lib.ImportPreset("", []byte(raw)); !errors.Is(err, errPreset) {
			t.Fatal(raw, err)
		}
	}
	card, err := lib.Import([]byte(`{"name":"A"}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "U", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lib.SetPrompts(card.ID, chat.ID, PromptChoice{PresetID: "../../wrong"}); !errors.Is(err, errUnknownPreset) {
		t.Fatal(err)
	}
	if _, err = lib.SetPrompts(card.ID, chat.ID, PromptChoice{Persona: Persona{ID: "missing"}}); !errors.Is(err, errPersona) {
		t.Fatal(err)
	}
	lib.busy = map[string]bool{chat.ID: true}
	if _, err = lib.SetPrompts(card.ID, chat.ID, PromptChoice{}); err == nil || err.Error() != "tavern/chat-busy" {
		t.Fatal(err)
	}
	if p, err := lib.Prompts(card.ID, chat.ID); err != nil || p.Choice != (PromptChoice{}) || len(p.Presets) != 0 {
		t.Fatal("unexpected changes")
	}
}
