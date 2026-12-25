package tavern

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

func directorBook(t *testing.T, id, source, raw string) worldBook {
	t.Helper()
	book, err := parseBook([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	book.id, book.source = id, source
	return book
}

// t18_director_prefetch_test.dart: expose only the winning loader identity
// and metadata. Native duplicates remain ambiguous, unlike V3 duplicate IDs.
func TestDirectorCatalogExecutionView(t *testing.T) {
	native := directorBook(t, "global", "global", `{"name":"Atlas","entries":{
        "a":{"uid":7,"comment":"duplicate"},
        "b":{"uid":"7","disable":true},
        "c":{"uid":8,"order":999,"disable":true,"comment":"Town","key":["private key"],"content":"private body"}
    }}`)
	card := directorBook(t, "a:card", "character", `{"entries":[
        {"id":9,"comment":"old","enabled":true},
        {"id":9,"comment":"new","enabled":true,"content":"private"}
    ]}`)
	other := native
	other.source = "chat"
	other.Name = "shadow"
	books := []worldBook{other, native, card}
	want := []directorCatalogEntry{
		{Reference: DirectorReference{Kind: "worldInfo", BookID: "a:card", UID: "9"}, Title: "new"},
		{Reference: DirectorReference{Kind: "worldInfo", BookID: "global", UID: "8"}, Title: "Town", BookTitle: "Atlas", Disabled: true},
	}
	got := directorCatalog(books, 1)
	if !slices.Equal(got, want) || strings.Contains(string(encoded(got)), "private") {
		t.Fatal(string(encoded(got)))
	}
	slices.Reverse(want)
	if got = directorCatalog(books, 2); !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

func TestDirectorCatalogLimit(t *testing.T) {
	book := worldBook{id: "bound"}
	for i := range 513 {
		book.Entries = append(book.Entries, worldEntry{uid: strconv.Itoa(i)})
	}
	catalog := directorCatalog([]worldBook{book}, 1)
	if len(catalog) != 512 || catalog[511].Reference.UID != "511" {
		t.Fatal(len(catalog))
	}
	valid := catalog[0].Reference
	guessed := valid
	guessed.UID = "512"
	output := &DirectOutput{Prefetch: []DirectorReference{guessed, valid, valid, {Kind: "memory", ID: "0"}}}
	if got := directorAllowed(output, catalog); !slices.Equal(got, []DirectorReference{valid}) {
		t.Fatal(got)
	}
}

func TestDirectorPrefetchCurrentBooksAndGates(t *testing.T) {
	book := directorBook(t, "bound", "", `{"entries":{
        "allowed":{"key":["unmatched"],"content":"ONCE={{incvar::admit}}"},
        "disabled":{"disable":true,"content":"BLOCKED"},
        "zero":{"useProbability":true,"probability":0,"content":"BLOCKED"},
        "condition":{"content":"@@additional_keys missing\nBLOCKED"},
        "bad":{"use_regex":true,"key":["["],"content":"BLOCKED"},
        "trigger":{"triggers":["continue"],"content":"BLOCKED"},
        "ambiguous":{"content":"BLOCKED"},
        "removed":{"content":"BLOCKED"}
    }}`)
	memory := directorBook(t, "changed", "", `{"entries":{"allowed":{"content":"BLOCKED"}}}`)
	catalog := directorCatalog([]worldBook{book, memory}, 1)
	output := &DirectOutput{}
	for _, entry := range catalog {
		output.Prefetch = append(output.Prefetch, entry.Reference)
	}
	rebound := directorBook(t, "rebound", "", `{"entries":{"allowed":{"content":"BLOCKED"}}}`)
	output.Prefetch = append(output.Prefetch, output.Prefetch[0],
		DirectorReference{Kind: "worldInfo", BookID: "rebound", UID: "allowed"},
		DirectorReference{Kind: "memory", ID: "allowed"})
	allowed := directorAllowed(output, catalog)
	// After publication, a formerly unique UID now has two matches. An
	// unbound book with a guessed identity becomes available too late.
	book.Entries[7] = book.Entries[6]
	memory.source = "memory"
	m := newMacros(macroCard{}, "Player")
	m.random = func() float64 { return .5 }
	m.applyDirector(output, allowed)
	messages, _, err := m.worldPrompt(t.Context(), tree{{Row: fields{}}}, Chat{}, "ask", []worldBook{book, rebound, memory})
	if err != nil {
		t.Fatal(err)
	}
	body := string(encoded(messages))
	if strings.Contains(body, "BLOCKED") || strings.Count(body, "ONCE=1") != 1 || m.expand("{{getvar::admit}}") != "1" {
		t.Fatal(body, m.local)
	}
}

func TestDirectorPrefetchWorldBudget(t *testing.T) {
	book := directorBook(t, "bound", "", `{"entries":{"a":{"content":"BLOCKED"}}}`)
	books := []worldBook{book}
	catalog := directorCatalog(books, 1)
	output := &DirectOutput{Prefetch: []DirectorReference{catalog[0].Reference}}
	m := newMacros(macroCard{}, "Player")
	m.applyDirector(output, directorAllowed(output, catalog))
	settings := defaultWorldSettings()
	settings.BudgetCap = 1
	root := tree{{Row: fields{}, WorldConfig: &worldConfig{Settings: settings}}}
	messages, _, err := m.worldPrompt(t.Context(), root, Chat{}, "ask", books)
	if err != nil || strings.Contains(string(encoded(messages)), "BLOCKED") {
		t.Fatal(messages, err)
	}
}

func TestDirectorBeatLiteral(t *testing.T) {
	book := directorBook(t, "bound", "", `{"entries":{"1":{"key":["wind"],"content":"BLOCKED"}}}`)
	beat := "wind {{incvar::mutated}}{{getglobalvar::private}}"
	output := &DirectOutput{Beat: beat, Notes: "BLOCKED",
		Suggestions: []DirectorSuggestion{{Text: "BLOCKED"}},
		Events:      []DirectorEvent{{Name: "BLOCKED", Data: "BLOCKED"}},
	}
	p := promptPreset{Context: 1024, Slots: []promptSlot{
		{ID: "worldInfoBefore", Role: "system", Depth: -1}, {ID: "chatHistory", Depth: -1},
	}}
	for _, preset := range []*promptPreset{nil, &p} {
		m := newMacros(macroCard{}, "Player")
		m.preset = preset
		m.global["private"] = "BLOCKED"
		m.applyDirector(output, nil)
		messages, _, err := m.worldPrompt(t.Context(), tree{{Row: fields{}}}, Chat{}, "ask", []worldBook{book})
		if err != nil {
			t.Fatal(err)
		}
		if len(messages) < 2 || !slices.Equal(messages[len(messages)-2:], []Message{{"system", beat}, {"user", "ask"}}) ||
			strings.Contains(string(encoded(messages)), "BLOCKED") || len(m.local) != 0 {
			t.Fatal(messages, m.local)
		}
	}
}

func TestDirectorBeatBudgetAndDepth(t *testing.T) {
	history := []Message{{"assistant", "prior"}, {"user", "now"}}
	m := newMacros(macroCard{}, "Player")
	m.preset = &promptPreset{Context: 1024, Slots: []promptSlot{{ID: "chatHistory", Depth: -1}}}
	m.applyDirector(&DirectOutput{Beat: "beat"}, nil)
	out := worldSections{depths: []worldDepth{{Depth: 1, Entries: []string{"world {{user}}"}}, {Depth: 0, Entries: []string{"tail"}}}}
	got, err := m.assemble(Chat{Messages: history}, worldInput{}, out)
	want := []Message{history[0], {"system", "world Player"}, {"system", "beat"}, history[1], {"system", "tail"}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatal(got, err)
	}
	m.preset.Context = 3 + promptCost(history[0]) + promptCost(history[1])
	got, err = m.assemble(Chat{Messages: history}, worldInput{}, worldSections{})
	if err != nil || !slices.Equal(got, history) {
		t.Fatal(got, err)
	}
}
