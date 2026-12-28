package tavern

import (
	"bytes"
	"reflect"
	"slices"
	"testing"
)

const localPackEvents = `{"director":{"eventRules":{"v":1,"rules":[
    {"id":"private-first","name":"bell","once":true,"when":true,
     "expect":[{"path":"","exists":true,"value":null},{"path":"/private-key","exists":false}],
     "do":[{"type":"notice","text":"private-notice"}]},
    {"id":"private-second","name":"bell","when":{"==":[2,2]},
     "do":[{"type":"unlock","kind":"achievement","id":"private-reward","title":"private-title"}]}
]}}}`

func eventPackSource(t *testing.T, id string) packDefinitionSource {
	t.Helper()
	return packDefinitionSource{id, storyFixture(t, `{"dshgo":`+localPackEvents+`}`)}
}

func TestPackEventLocalIdentity(t *testing.T) {
	packs := stateConfigPacks("a", "b")
	sources := []packDefinitionSource{eventPackSource(t, "a"), eventPackSource(t, "b")}
	compose := func() []packEventHandler {
		t.Helper()
		c := composePackEvents(nil, packs, sources)
		if !c.present || len(c.handlers) != 4 || len(c.issues) != 0 {
			t.Fatal("local composition", len(c.handlers), c.issues)
		}
		return c.handlers
	}
	initial := compose()
	// Dart hashes the sorted {name,source} only, not the registry version.
	const wire = "dshgo.pack.event:e70472e893fab0463b37b8504d23024a0019f9e334b775effbbbdf851481f09f"
	if initial[0].wireName != wire || initial[1].wireName != wire || initial[2].wireName == wire ||
		initial[2].id != initial[0].id || initial[0].source.bindingID != "a" || initial[2].source.bindingID != "b" ||
		!initial[0].once || initial[1].index != 1 {
		t.Fatal("source-local wire or handler identity")
	}
	packs[0].Bindings[0].PackRef.PackVersion = "v2"
	if compose()[0].wireName != wire {
		t.Fatal("content version reset a consumption identity")
	}
	packs[0].Bindings[0].OnceEpoch++
	next := compose()
	if next[0].wireName == wire || next[2].wireName != initial[2].wireName {
		t.Fatal("epoch crossed bindings")
	}
	packs[0].Bindings[0].Enabled = false
	packs[0].Bindings[1].Removed = true
	if c := composePackEvents(nil, packs, sources); c.present || len(c.handlers) != 0 {
		t.Fatal("inactive handlers")
	}
}

func TestPackEventGuardsAndActions(t *testing.T) {
	src := eventPackSource(t, "a")
	registry := src.manifest["dshgo"].(storyObject)["director"].(storyObject)["eventRules"].(storyObject)
	add := func(raw string) { registry["rules"] = append(registry["rules"].([]any), storyFixture(t, raw)) }
	for _, raw := range []string{`{"type":"state","ops":[]}`, `{"type":"prompt","text":"private-prompt"}`, `{"type":"event","name":"bell","data":null}`} {
		add(`{"name":"bell","id":"` + storyFixture(t, raw)["type"].(string) + `","when":true,"do":[{"type":"notice","text":"reject too"},` + raw + `]}`)
	}
	add(`{"id":"empty","name":"bell","when":true,"do":[]}`)
	add(`{"id":"skip","name":"bell","when":false,"do":[{"type":"notice","text":"hidden"}]}`)
	add(`{"id":"broken","name":"bell","when":{"/":[1,0]},"do":[{"type":"notice","text":"hidden"}]}`)
	add(`{"id":"missing","name":"bell","when":true,"expect":[{"path":"/unknown","exists":true,"value":null}],"do":[{"type":"notice","text":"hidden"}]}`)
	add(`{"id":"dup","name":"bell","when":true,"do":[{"type":"notice","text":"hidden"}]}`)
	add(`{"id":"dup"}`)
	c := composePackEvents(nil, stateConfigPacks("a", "b"), []packDefinitionSource{src, eventPackSource(t, "b")})
	if len(c.handlers) != 5 || !hasPackPrompt(c.handlers[2]) || c.handlers[3].source.bindingID != "b" {
		t.Fatal("bad siblings or mixed actions admitted", len(c.handlers))
	}
	for _, code := range []string{"card_event_guard", "card_event_action", "card_event_duplicate_id", "card_event_rule"} {
		if !slices.Contains(c.issues, code) {
			t.Fatal("missing diagnostic", code)
		}
	}
}

func TestPackEventMalformedHost(t *testing.T) {
	l, host, _ := directorLibrary(t, `{"name":"Host","extensions":{"dshgo":null}}`, "")
	v := turnStoryPack(t, l, "local", "1", localPackEvents)
	target := PackTarget{Kind: "character", CardID: host}
	before, err := l.Bindings(target)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := l.PreviewBindings(target, before.Token, []PackEdit{{Kind: "create", PackRef: &v.Ref, ClientKey: "draft"}})
	if err != nil || preview.Composition == nil || preview.Composition.Events == nil {
		t.Fatal("missing event review", err)
	}
	if got := preview.Composition.Events; got.Handlers != 0 || !slices.Equal(got.Issues, []string{"dshgo_source_shape"}) {
		t.Fatal("malformed host was treated as absent", got)
	}
}

func TestPackEventCompositionRefusesUnsafeSources(t *testing.T) {
	packs := stateConfigPacks("a", "b")
	first := eventPackSource(t, "a")
	for _, tc := range []struct{ name, raw, code string }{
		{"version", `{"dshgo":{"v":2}}`, "dshgo_source_version"},
		{"secret", `{"dshgo":{"director":{"secretSlots":{}}}}`, "state-protected"},
		{"story", `{"dshgo":{"story":{}}}`, "not_composed"},
		{"state", `{"dshgo":{"state":null}}`, "not_composed"},
		{"patch", `{"schemaPatches":[{}]}`, "not_composed"},
		{"carrier", `{"dshgo":{"director":null}}`, "director_source_shape"},
		{"null", `{"dshgo":{"director":{"eventRules":null}}}`, "card_events_shape"},
		{"registry", `{"dshgo":{"director":{"eventRules":{"v":2,"rules":[]}}}}`, "card_events_version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := packDefinitionSource{"b", storyFixture(t, tc.raw)}
			c := composePackEvents(nil, packs, []packDefinitionSource{first, other})
			if !c.present || len(c.handlers) > 0 || !slices.Contains(c.issues, tc.code) {
				t.Fatal(c.issues)
			}
		})
	}
	if c := composePackEvents(nil, packs, []packDefinitionSource{first}); len(c.handlers) > 0 || !slices.Contains(c.issues, "gameplay_state_unavailable") {
		t.Fatal("missing enabled source")
	}
	if c := composePackEvents(storyFixture(t, `{"director":{"eventRules":{"v":2,"rules":[]}}}`), stateConfigPacks("a"), []packDefinitionSource{first}); len(c.handlers) > 0 || !slices.Contains(c.issues, "not_composed") {
		t.Fatal("borrowed legacy authorization")
	}
	second := eventPackSource(t, "b")
	sources := []packDefinitionSource{first, second}
	second.manifest["references"] = []any{storyObject{"pointer": "/director/eventRules/rules/0/name", "kind": "event", "source": "self", "localId": "bell"}}
	if c := composePackEvents(nil, packs, sources); len(c.handlers) > 0 || !slices.Contains(c.issues, "unsupported_reference") {
		t.Fatal("explicit target fell back to raw name")
	}
	delete(second.manifest, "references")
	registry := second.manifest["dshgo"].(storyObject)["director"].(storyObject)["eventRules"].(storyObject)
	registry["rules"] = make([]any, 254)
	if c := composePackEvents(nil, packs, sources); len(c.handlers) != 2 {
		t.Fatal("exact declaration limit")
	}
	registry["rules"] = make([]any, 255)
	if c := composePackEvents(nil, packs, sources); len(c.handlers) > 0 || !slices.Contains(c.issues, "event_rules_composition_limit") {
		t.Fatal("malformed rows bypassed declaration budget")
	}
}

func TestPackEventGroupPreview(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	v := turnStoryPack(t, l, "local", "1", localPackEvents)
	addBound(t, l, PackTarget{Kind: "global"}, v)
	addBound(t, l, PackTarget{Kind: "character", CardID: host}, v)
	addBound(t, l, PackTarget{Kind: "character", CardID: chat.Group.Members[0].CharacterID}, v)
	target := PackTarget{Kind: "chat", CardID: host, ChatID: chat.ID}
	before, err := l.Bindings(target)
	if err != nil {
		t.Fatal(err)
	}
	draft := PackEdit{Kind: "create", PackRef: &v.Ref, ClientKey: "draft"}
	preview, err := l.PreviewBindings(target, before.Token, []PackEdit{draft})
	if err != nil || preview.Composition == nil || preview.Composition.Events == nil {
		t.Fatal("missing group review", err)
	}
	if got := preview.Composition.Events; got.Handlers != 6 || len(got.Issues) != 0 {
		t.Fatal("counted roster events or missed host", got)
	}
	for _, hidden := range []string{"bell", "private-first", "private-key", "private-notice", "private-title", "private-reward", "dshgo.pack.event:"} {
		if bytes.Contains(encoded(preview), []byte(hidden)) {
			t.Fatal("private event detail escaped preview")
		}
	}
	if after, err := l.Bindings(target); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("preview persisted a draft", err)
	}
}
