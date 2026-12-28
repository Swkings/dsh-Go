package tavern

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

func stateConfigPacks(ids ...string) directorPacks {
	packs := directorPacks{{Scope: PackScope{Kind: "global"}}}
	for i, id := range ids {
		packs[0].Bindings = append(packs[0].Bindings, PackBinding{
			BindingID: id, Enabled: true, OnceEpoch: i + 1, PackRef: PackRef{"installed", "v1"},
		})
	}
	return packs
}

func TestPackStateConfigBranches(t *testing.T) {
	card := fields{
		"name": encoded("unrelated-name"),
		"stateDefinition": []byte(`{"schema":{"type":"object"},"init":{"cargo":9007199254740993},
			"rules":[{"id":"same","when":true,"do":[]}]}`),
	}
	packs := stateConfigPacks("first", "second", "prompts")
	sources := []packDefinitionSource{
		{"first", storyFixture(t, `{"schemaPatches":[{"path":"/cargo","node":{"type":"integer"}}],
			"dshgo":{"state":{"rules":[null,{"id":"same","once":true,"when":true,"do":[{"type":"notice","text":"private-action"}]}]}}}`)},
		{"second", storyFixture(t, `{"dshgo":{"state":{"rules":[{"id":"same","when":true,"do":[]}]}}}`)},
		{"prompts", storyFixture(t, `{"resources":[{"path":"unrelated-resource"}],"dshgo":{"tools":"unrelated-tool"}}`)},
	}
	cfg := composePackStateConfig(card, packs, sources, false)
	if cfg == nil || !strings.HasPrefix(cfg.id, "go-state-v1-") || cfg.fallback ||
		bytes.Contains(encoded(cfg.snapshot), []byte("unrelated-")) {
		t.Fatal("missing or overly broad projection")
	}
	doc := tree{{Row: fields{}}}
	adopt := func(c *packStateConfig) int {
		t.Helper()
		leaf := doc.append(0, messageRow("user", "turn", true))
		saved := fields{}
		c.adopt(doc, saved)
		if len(saved) != 1 || storyJSON(saved[packConfigKey]) != c.id || doc[leaf].putMacroState(saved) != nil {
			t.Fatal("unexpected portable checkpoint")
		}
		return leaf
	}
	one := adopt(cfg)
	same := composePackStateConfig(card, packs, sources, true)
	adopt(same)
	if same.id != cfg.id || len(doc[0].PackStates) != 1 {
		t.Fatal("identical configuration was not reused")
	}
	packs[0].Bindings[0].PackRef.PackVersion = "v2"
	changed := composePackStateConfig(card, packs, sources, true)
	if changed.id == cfg.id {
		t.Fatal("version change with identical values reused a stale identity")
	}
	packs[0].Bindings[0].OnceEpoch++
	sources[0].manifest["schemaPatches"].([]any)[0].(storyObject)["node"] = storyObject{"type": "number"}
	next := composePackStateConfig(card, packs, sources, true)
	two := adopt(next)
	if changed.id == next.id || len(doc[0].PackStates) != 2 {
		t.Fatal("snapshot replacement")
	}
	child := doc.append(one, messageRow("user", "later", true))
	var loaded tree
	if json.Unmarshal(encoded(doc), &loaded) != nil {
		t.Fatal("cannot reload tree")
	}
	old, ok := loaded.savedPackState(child)
	if !ok || old.id != cfg.id || !maps.Equal(old.active, cfg.active) || len(old.active) != 3 ||
		old.active["first"].onceEpoch != 1 || old.composition.root.props["cargo"].types[0] != "integer" {
		t.Fatal("historical sources drifted")
	}
	rules := old.composition.rules
	if len(rules) != 3 || rules[0].bindingID != "" || rules[1].bindingID != "first" || rules[1].index != 1 ||
		rules[2].bindingID != "second" || rules[2].index != 0 || rules[1].actions[0].(storyObject)["text"] != "private-action" ||
		!bytes.Contains(encoded(old.composition.state), []byte("9007199254740993")) {
		t.Fatal("flattened rules, original indices or exact integers were lost")
	}
	if current, ok := loaded.savedPackState(two); !ok || current.id != next.id || current.active["first"].onceEpoch != 2 {
		t.Fatal("wrong sibling")
	}
	if err := loaded.prepareStoryExport(); err != nil {
		t.Fatal(err)
	}
	out := loaded.jsonl()
	if !bytes.Contains(out, []byte(cfg.id)) || bytes.Contains(out, []byte("private-action")) ||
		bytes.Contains(out, []byte("installed")) || bytes.Contains(out, []byte("PackStates")) {
		t.Fatal("portable export crossed the private boundary")
	}
	foreign, err := parseTree(out)
	if err != nil {
		t.Fatal(err)
	}
	if got, trusted := foreign.savedPackState(foreign.leaf()); trusted || got != nil {
		t.Fatal("portable reference acquired local authority")
	}
}

func TestPackStateConfigAdmission(t *testing.T) {
	card := fields{"stateDefinition": []byte(`{"schema":{"type":"object"}}`)}
	packs := stateConfigPacks("a", "b")
	const rule = `{"rules":[{"id":"one","when":true,"do":[{"type":"event","name":"open","data":{}}]}]}`
	const inert = `{"dshgo":{"state":` + rule + `}}`
	load := func(a, b string) *packStateConfig {
		return composePackStateConfig(card, packs, []packDefinitionSource{
			{"a", storyFixture(t, a)}, {"b", storyFixture(t, b)},
		}, false)
	}
	if load(`{"schemaPatches":[]}`, `{}`) != nil || load(inert, `{}`).id == "" {
		t.Fatal("non-declaration or untargeted effect")
	}
	if c := load(`{"schemaPatches":[{"path":"/hp","node":{"type":"integer"}}]}`, `{}`); c.id == "" || c.fallback {
		t.Fatal("patch-only composition was not adopted")
	}
	for _, tc := range [][2]string{
		{`{"dshgo":{"state":null}}`, `{}`},
		{`{"dshgo":{"state":{"schema":{}}}}`, `{}`},
		{`{"schemaPatches":[{"path":"/missing/x","node":{}}]}`, `{}`},
		{`{"schemaPatches":[{"path":"","node":null}]}`, `{}`},
		{inert, `{"dshgo":{"story":{"outline":"private"}}}`},
		{`{"dshgo":{"state":{},"director":{"secretSlots":[]}}}`, `{"dshgo":{"director":{"secretSlots":null}}}`},
		{`{"dshgo":{"state":{},"director":{"eventRules":{}}}}`, `{"dshgo":{"director":{"eventRules":null}}}`},
		{`{"dshgo":{"state":` + rule + `},"references":[{"pointer":"/state/rules/0/do/0/name","kind":"event","source":"self","localId":"open"}]}`, `{}`},
	} {
		cfg := load(tc[0], tc[1])
		doc, saved := tree{{}}, fields{}
		cfg.adopt(doc, saved)
		if cfg == nil || cfg.id != "" || cfg.fallback || len(doc[0].PackStates)+len(saved) != 0 {
			t.Fatal("incompatible state combination fell back to the card")
		}
	}
	card["story"] = []byte(`{"outline":"retired"}`)
	if load(inert, `{}`).id != "" || load(inert, `{"dshgo":{"story":null}}`).id == "" {
		t.Fatal("explicit null did not supersede an earlier story")
	}
}

func TestPackStateConfigFallback(t *testing.T) {
	packs := stateConfigPacks("disabled", "prompts")
	packs[0].Bindings[0].Enabled = false
	sources := []packDefinitionSource{
		{"disabled", storyFixture(t, `{"dshgo":{"state":{"summary":"disabled"}}}`)},
		{"prompts", storyObject{}},
	}
	card := fields{"stateDefinition": []byte(`{"schema":{"type":"object"}}`)}
	if composePackStateConfig(card, packs, sources, false) != nil {
		t.Fatal("ordinary sibling adopted a disabled declaration")
	}
	cfg := composePackStateConfig(card, packs, sources, true)
	if cfg == nil || cfg.id == "" || !cfg.fallback || len(cfg.active) != 1 || cfg.active["prompts"].onceEpoch != 2 {
		t.Fatal("missing prompt source on card fallback")
	}
	doc := tree{{Row: fields{}}}
	if c, ok := doc.savedPackState(0); !ok || c != nil {
		t.Fatal("empty checkpoint is not a corrupt reference")
	}
	saved := fields{}
	cfg.adopt(doc, saved)
	doc[0].Row["chat_metadata"] = encoded(saved)
	if current, ok := doc.savedPackState(0); !ok || !current.fallback || !maps.Equal(current.active, cfg.active) {
		t.Fatal("could not reload the group initial state")
	}
	if c := composePackStateConfig(card, nil, nil, true); !c.fallback || c.id == "" || len(c.active) != 0 {
		t.Fatal("compatible card alone cannot replace history")
	}
	if c := composePackStateConfig(nil, nil, nil, true); !c.fallback || c.id != "" {
		t.Fatal("card without schema replaced historical state")
	}
	snapshot := doc[0].PackStates[cfg.id]
	snapshot.Bindings[0].OnceEpoch++
	if c, ok := doc.savedPackState(0); ok || c != nil {
		t.Fatal("changed once identity was trusted")
	}
	for _, raw := range []json.RawMessage{encoded("go-story-v1-other"), encoded(nil), encoded(5)} {
		doc[0].Row["chat_metadata"] = encoded(fields{packConfigKey: raw})
		if c, ok := doc.savedPackState(0); ok || c != nil {
			t.Fatal("foreign or invalid reference was trusted")
		}
	}
}
