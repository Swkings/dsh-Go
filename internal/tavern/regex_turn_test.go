package tavern

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRegexTurn(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Guide","first_mes":"hello","extensions":{"regex_scripts":[
 {"findRegex":"hello","replaceString":"hi {{user}}","placement":[2]},
 {"findRegex":"hi","replaceString":"shown","placement":[2],"markdownOnly":true,"maxDepth":0},
 {"findRegex":"ask","replaceString":"request","placement":[1]},
 {"findRegex":"request","replaceString":"prompt","placement":[1],"promptOnly":true,"maxDepth":0},
 {"findRegex":"next","replaceString":"answer {{lastMessage}}","placement":[2]},
 {"findRegex":"answer","replaceString":"display {{incglobalvar::view}}","placement":[2],"markdownOnly":true},
 {"findRegex":"edit","replaceString":"updated","placement":[2],"runOnEdit":true},
 {"findRegex":"(?<=x)y","replaceString":"no","placement":[2]},
 {"findRegex":"(invalid","replaceString":"no","placement":[2],"disabled":true}
 ]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "Ada", "")
	if err != nil || len(chat.Messages) != 1 || chat.Messages[0].Content != "hi Ada" || chat.Branches[0].Display == nil || *chat.Branches[0].Display != "shown Ada" || chat.RegexSkipped != 1 {
		t.Fatalf("greeting %+v, %v", chat, err)
	}
	ch, prompts := promptModel(t)
	out, err := lib.Generate(t.Context(), card.ID, chat.ID, "ask", ch, Channel{}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	prompt := <-prompts
	if !slices.Contains(prompt, Message{"assistant", "hi Ada"}) || prompt[len(prompt)-1] != (Message{"user", "prompt"}) {
		t.Fatalf("prompt: %v", prompt)
	}
	if len(out.Messages) != 3 || out.Messages[1].Content != "request" || out.Messages[2].Content != "answer next" || out.Branches[0].Display != nil || out.Branches[2].Display == nil || *out.Branches[2].Display != "display 1 next" {
		t.Fatalf("answer %+v", out)
	}
	if variables, err := lib.globalVars(); err != nil || len(variables) != 0 {
		t.Fatalf("display committed state: %v, %v", variables, err)
	}
	raw, err := lib.Export(card.ID, chat.ID)
	if err != nil || !bytes.Contains(raw, []byte("answer next")) || bytes.Contains(raw, []byte("display")) || bytes.Contains(raw, []byte("prompt")) {
		t.Fatal("exported noncanonical data", err)
	}
	updated, err := lib.Change(card.ID, chat.ID, out.Branches[2].Node, "edit", "edit next")
	if err != nil || updated.Messages[2].Content != "updated next" {
		t.Fatalf("edit %+v, %v", updated, err)
	}
}

func TestRegexGlobalMigration(t *testing.T) {
	src := legacyV5(t)
	fixtureFile(t, filepath.Join(src, "settings.json"), []byte(`{"version":1,"settings":{"globalRegexScripts":[{"findRegex":"启程","replaceString":"A","placement":[1],"markdownOnly":true}],"managedRegexScripts":[{"findRegex":"A","replaceString":"illegal","placement":[1],"markdownOnly":true}]}}`))
	fixtureFile(t, filepath.Join(src, regexLibraryFile), []byte(`{"version":1,"scripts":[
 {"id":"m","raw":{"findRegex":"A","replaceString":"B","placement":[1],"markdownOnly":true,"foreign":"DO-NOT-COPY"},"sourceText":"DO-NOT-COPY","importedAt":"2026-01-01T00:00:00.000Z","diagnostics":[]},
 {"id":"disabled","raw":{"findRegex":"B","replaceString":"illegal","placement":[1],"markdownOnly":true},"sourceText":"DO-NOT-COPY","importedAt":"2026-01-01T00:00:00","diagnostics":[{"status":"incompatible","code":"unknown","path":"$","message":"invalid"}]}]}`))
	fixtureSQL(t, src, `INSERT INTO chats(id,character_id,title,created_at,updated_at,metadata,settings)
 VALUES('off','card','Off',1,2,'{}','{"regexEnabled":false}');
 INSERT INTO nodes(id,chat_id,parent_id,depth,role,speaker,text,at,extra) VALUES ('silent','off',NULL,1,'user','游客','启程',1,'{}');
 UPDATE chats SET selected_root_id='silent',current_leaf_id='silent' WHERE id='off';`)
	lib := Library{dir: t.TempDir()}
	p, err := lib.Preview(t.Context(), zipFixture(t, src, false))
	if err != nil || p.Regexes != 3 {
		t.Fatalf("preview %+v, %v", p, err)
	}
	if err = lib.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	card, id := legacyID("card", "card"), legacyID("chat", "story")
	check := func(expected string) {
		t.Helper()
		chat, err := lib.Open(card, id)
		if err != nil || len(chat.Messages) != 3 || chat.Messages[2].Content != "启程" || chat.Branches[2].Display == nil || *chat.Branches[2].Display != expected {
			t.Fatalf("view %+v, %v", chat, err)
		}
	}
	check("B")
	preset, err := lib.ImportPreset("preset", []byte(`{"prompts":[],"extensions":{"regex_scripts":[{"findRegex":"B","replaceString":"C","placement":[1],"markdownOnly":true}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lib.SetPrompts(card, id, PromptChoice{PresetID: preset.ID}); err != nil {
		t.Fatal(err)
	}
	check("C")
	off, err := lib.Open(card, legacyID("chat", "off"))
	if err != nil || len(off.Messages) != 1 || off.Branches[0].Display != nil {
		t.Fatalf("disabled %+v, %v", off, err)
	}
	files, err := filepath.Glob(filepath.Join(lib.dir, "regexes", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil || bytes.Contains(raw, []byte("DO-NOT-COPY")) {
		t.Fatal("unexpected script source", err)
	}
}

func TestRegexScopeAndEscaping(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	preset, err := parsePreset("SPreset", []byte(`{"extensions":{"SPreset":{"RegexBinding":{"regexes":[{"findRegex":"<name>","replaceString":"{{user}}","placement":[1]}]}}}}`), false)
	if err != nil {
		t.Fatal(err)
	}
	card := macroCard{rules: []regexRule{{Pattern: "{{user}}", Substitute: 2, Replacement: "found", Placement: []int{regexUser}}}}
	for _, tc := range []struct{ settings, expected string }{
		{`{}`, "found"},
		{`{"spresetRuntimeMode":"external"}`, "<name>"},
		{`{"presetRegexEnabled":false}`, "<name>"},
		{`{"characterRegexEnabled":false}`, "A.+(1)/"},
		{`{"disabledCharacterRegex":["card"]}`, "A.+(1)/"},
		{`{"SPreset":{"RegexBinding":{"activationOrder":[1,0,2]}}}`, "A.+(1)/"},
	} {
		m := newMacros(card, "A.+(1)/")
		m.preset = &preset
		migration := migration{}
		profile, err := migration.stageRegex(regexSettings{}.overlay([]byte(tc.settings)), "card")
		if err != nil {
			t.Fatal(err)
		}
		if err = m.configureRegex(&lib, profile); err != nil {
			t.Fatal(err)
		}
		if got := m.applyRegex("<name>", regexCall{placement: regexUser}); got != tc.expected {
			t.Errorf("settings %q got %q, want %q", tc.settings, got, tc.expected)
		}
		if got := m.applyRegex("Afoo1/", regexCall{placement: regexUser}); got != "Afoo1/" {
			t.Error("unescaped pattern macro", got)
		}
	}
}

func TestRegexJSONLNarrator(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"name":"A","extensions":{"regex_scripts":[{"placement":[3],"findRegex":"text","replaceString":"stage","markdownOnly":true}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "", `{}
 {"mes":"text","extra":{"type":"narrator"}}
 {"mes":"text","extra":{"type":"narrator","dshgo":{"chatJsonl":{"version":1,"role":"character"}}}}
 {"mes":"text","extra":{"dshgo":{"chatJsonl":{"version":1,"role":"narrator"}}}}`)
	if err != nil || len(chat.Branches) != 3 || chat.Branches[0].Display == nil || *chat.Branches[0].Display != "stage" || chat.Branches[1].Display != nil || chat.Branches[2].Display == nil {
		t.Fatalf("narrator %+v, %v", chat, err)
	}
}

func TestRegexWorldAndBounds(t *testing.T) {
	b, err := parseBook([]byte(`{"entries":[{"keys":["dock"],"enabled":true,"insertion_order":20,"content":"Insert","extensions":{"position":4,"role":1,"depth":1}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	turn := newMacros(macroCard{Card: Card{Name: "Keeper"}}, "Guest")
	turn.regex.add([]regexRule{{Pattern: "Insert", Replacement: "Lore", Placement: []int{regexWorld}, Prompt: true}, {Pattern: "/./g", Placement: []int{regexUser}, Replacement: "x"}}, false)
	messages, _, err := turn.worldPrompt(t.Context(), tree{{Row: fields{}}}, Chat{User: "Guest"}, "", []worldBook{b})
	if err != nil || slices.Contains(messages, Message{"user", "Lore"}) {
		t.Fatal(messages, err)
	}
	turn.regex = turn.regex[:1]
	messages, _, err = turn.worldPrompt(t.Context(), tree{{Row: fields{}}}, Chat{User: "Guest"}, "dock", []worldBook{b})
	if err != nil || !slices.Contains(messages, Message{"user", "Lore"}) {
		t.Fatal(messages, err)
	}
	for _, r := range []regexRule{{Pattern: "/./g", Replacement: "x"}, {Pattern: "(.+)", Replacement: strings.Repeat("$1", 128)},
		{Pattern: "/./g", Replacement: "{{incglobalvar::limit}}" + strings.Repeat("x", 8192)}} {
		r.Placement = []int{regexAI}
		var set regexSet
		set.add([]regexRule{r}, false)
		input := strings.Repeat("A", regexReplacements+1)
		if strings.HasPrefix(r.Replacement, "{{") {
			input = input[:300]
		}
		if got := set.apply(input, regexCall{placement: regexAI}, turn.regexExpand, &turn); got != input || set.skipped() != 1 || len(turn.global) != 0 {
			t.Error("unbounded replacement")
		}
	}
}
