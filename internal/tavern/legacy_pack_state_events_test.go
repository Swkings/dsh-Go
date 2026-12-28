package tavern

import (
	"bytes"
	"fmt"
	"testing"
)

func TestLegacyPackStateEventAuthority(t *testing.T) {
	doc := tree{{Row: fields{}}}
	packs := stateConfigPacks("a")
	sources := []packDefinitionSource{{"a", nativeEventManifest(t, "v1")}}
	current := func() *packEventConfig { return doc.currentPackState(nil, packs, sources).nativeEvents() }
	s := current().composition.native.snapshot
	s.bindLegacyVersions([]string{"v1"})
	s.LegacyCheck = s.configID()
	id := fmt.Sprintf("%x", s.Sources)
	doc[0].PackStates = map[string]packStateSnapshot{id: s}
	load := func(domain string) bool {
		saved := fields{packConfigKey: encoded(id), "messageVariables": []byte(`{"dshgo":{"cargo":9,"locked":7}}`),
			packRuntimeKey: []byte(`{"v":1,"bindings":{"a":{"installedPackId":"installed","onceEpoch":1,"rules":["private-mixed"],"events":` + domain + `}}}`)}
		doc[0].Row["chat_metadata"] = encoded(saved)
		_, trusted := doc.savedPackEvents(0)
		return trusted && current().stateRegistry(doc, 0) != ""
	}
	const good = `{"consumed":[{"eventId":"x","handlerId":"private-mixed"}],"once":["private-mixed"]}`
	if !load(good) || len(current().admitted(doc, 0).handlers) != 0 {
		t.Fatal("archived consumption is not an authorization")
	}
	doc[0].PackStateGrant = &packEventGrant{Registry: current().stateRegistry(doc, 0), ID: "granted"}
	if len(current().admitted(doc, 0).handlers) != 2 {
		t.Fatal("user grant ignored")
	}
	packs[0].Bindings[0].PackRef.PackVersion = "v2"
	if current().stateRegistry(doc, 0) != "" {
		t.Fatal("changed source bridged the grant")
	}
	packs[0].Bindings[0].PackRef.PackVersion = "v1"
	for _, domain := range []string{
		`{"once":["private-mixed"]}`,
		`{"consumed":[{"eventId":"x","handlerId":"private-mixed"}]}`,
		`{"consumed":[{"eventId":"x","handlerId":"private-plain"}],"once":["private-plain"]}`,
		`{"consumed":[{"eventId":"x","handlerId":"unknown"}]}`,
		`{"consumed":[{"eventId":"x","handlerId":"private-plain"}],"pendingPrompts":[{"id":"p","text":"private"}]}`,
		`{"consumed":[{"eventId":"x","handlerId":"private-plain"}],"future":{}}`,
		`{"consumed":[null]}`,
		`null`,
	} {
		if load(domain) || len(current().admitted(doc, 0).handlers) != 0 {
			t.Fatal("damaged domain reused authorization")
		}
	}
}

func TestLegacyPackEventAuditReplacement(t *testing.T) {
	n := node{LegacyPackEventAudit: true, Row: fields{"extra": []byte(`{"dshgo":{"directorEventEffects":[{"type":"notice","text":"private"}]}}`)}}
	result := storyObject{}
	n.eventSummary(result, true, nil, nil)
	if bytes.Contains(encoded(result), []byte("private")) {
		t.Fatal("imported audit exposed")
	}
	if err := n.publishEventEffects("new", []any{storyObject{"type": "notice", "text": "local"}}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	n.eventSummary(result, true, nil, nil)
	if !bytes.Contains(encoded(result), []byte("local")) || n.LegacyPackEventAudit {
		t.Fatal("local audit hidden")
	}
}

func TestLegacyPackStateRegistryOwnership(t *testing.T) {
	source := nativeEventManifest(t, "v1")
	raw := source["dshgo"].(storyObject)["director"].(storyObject)["eventRules"]
	cfg := composePackStateConfig(nil, stateConfigPacks("a"), []packDefinitionSource{{"a", source}}, false)
	ref := storyObject{"kind": "pack", "bindingId": "a"}
	refs := map[string]storyObject{"a": ref}
	handlers := []any{}
	for i, id := range []string{"private-mixed", "private-plain"} {
		handlers = append(handlers, storyObject{"index": i, "localId": id, "name": "bell", "sourcePath": fmt.Sprintf("/director/eventRules/rules/%d", i)})
	}
	registry := storyObject{"source": ref, "raw": raw, "executable": true, "issues": []any{}, "handlers": handlers}
	facts := storyObject{"present": true, "registries": []any{registry}}
	check := func() bool { return cfg.matchesLegacyRegistries(refs, facts, storyObject{}) }
	if !check() {
		t.Fatal("expected exact registry")
	}
	registry["source"] = storyObject{"kind": "pack", "bindingId": "b"}
	if check() {
		t.Fatal("different binding accepted")
	}
	registry["source"] = ref
	handlers[0], handlers[1] = handlers[1], handlers[0]
	if check() {
		t.Fatal("same name hid a swapped handler")
	}
}
