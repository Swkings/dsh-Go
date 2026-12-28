package tavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
)

func packRuleFixture(t *testing.T, id, rules string) packDefinitionSource {
	t.Helper()
	return packDefinitionSource{id, storyFixture(t, `{"dshgo":{"v":1,"state":{"rules":[`+rules+`]}}}`)}
}

const packRuleCounter = `{"state":{"schema":{"type":"integer","default":0}}}`

// Same local ID on the card and two bindings of one installation, as in
// gameplay_state_runtime_test.dart. A version upgrade is not a reset.
func TestPackStateRulesBindingEpoch(t *testing.T) {
	rule := func(n int) string {
		return fmt.Sprintf(`{"id":"same","once":true,"when":true,"do":[
			{"type":"state","ops":[{"op":"add","path":"","value":%d,"why":"turn"}]}]}`, n)
	}
	host := storyFixture(t, `{"state":{"schema":{"type":"integer","default":0},"rules":[`+rule(1)+`]}}`)
	first := packRuleFixture(t, "a", rule(10))
	second := packRuleFixture(t, "b", rule(100))
	packs := directorPacks{{Bindings: []PackBinding{
		{BindingID: "a", PackRef: PackRef{"pack", "1"}, OnceEpoch: 1, Enabled: true},
		{BindingID: "b", PackRef: PackRef{"pack", "1"}, OnceEpoch: 1, Enabled: true},
	}}}
	saved := fields{
		"dshgoStateRuntime": []byte(`{"version":1,"future":true}`),
		packRuntimeKey: []byte(`{"v":1,"bindings":{
			"a":{"installedPackId":"pack","onceEpoch":1,"worldInfo":{"kept":true},"events":{"once":["a"]},"future":9007199254740993},
			"other":{"opaque":"private-unrelated"}}}`),
	}
	finish := func(sources ...packDefinitionSource) stateResult {
		c := composePackState(host, sources)
		return startPackStateSession(c, activePackRules(packs, sources), saved).finish(true)
	}
	r := finish(first, second)
	want := storyJSON([]byte(`{"v":1,"bindings":{
		"a":{"installedPackId":"pack","onceEpoch":1,"rules":["same"],"worldInfo":{"kept":true},"events":{"once":["a"]},"future":9007199254740993},
		"b":{"installedPackId":"pack","onceEpoch":1,"rules":["same"]},"other":{"opaque":"private-unrelated"}}}`))
	if !r.Applied || !r.Changed || !stateEqual(r.Value, 111) || !stateEqual(storyJSON(r.PackRuntime), want) ||
		!stateEqual(r.Runtime, storyFixture(t, `{"version":1,"future":true,"firedRules":["id:same"]}`)) ||
		bytes.Contains(encoded(r), []byte("private-unrelated")) {
		t.Fatal("independent once records or private ledger were lost")
	}
	for i, id := range []string{"", "a", "b"} {
		judgment := r.Receipts[i*2].(storyObject)
		op := r.Receipts[i*2+1].(storyObject)
		if judgment["consumedOnce"] != true || judgment["source"] != "id:same" || op["source"] != "id:same" {
			t.Fatal("incorrect rule judgment", i)
		}
		if id == "" {
			if judgment["executionSource"] != nil || op["localId"] != nil {
				t.Fatal("changed the legacy receipt")
			}
		} else if !stateEqual(judgment["executionSource"], (packExecutionSource{"pack", id, 1}).identity()) ||
			!stateEqual(op["executionSource"], judgment["executionSource"]) || op["localId"] != "same" ||
			judgment["sourceIndex"] != 0 || op["sourceIndex"] != nil {
			t.Fatal("lost the declaring source", i)
		}
	}
	saved["messageVariables"] = encoded(storyObject{"dshgo": r.Value})
	saved["dshgoStateRuntime"], saved[packRuntimeKey] = encoded(r.Runtime), r.PackRuntime
	packs[0].Bindings[0].PackRef.PackVersion = "2"
	first = packRuleFixture(t, "a", rule(1000))
	repeated := finish(second, first)
	if !repeated.Applied || repeated.Changed || len(repeated.Receipts) != 3 || repeated.PackRuntime != nil {
		t.Fatal("version or order reset once records")
	}
	packs[0].Bindings[0].OnceEpoch++
	got := finish(second, first)
	reset := storyCopy(want).(storyObject)
	reset["bindings"].(storyObject)["a"] = storyJSON([]byte(`{"installedPackId":"pack","onceEpoch":2,"rules":["same"],"future":9007199254740993}`))
	if !stateEqual(got.Value, 1111) || !stateEqual(storyJSON(got.PackRuntime), reset) ||
		!stateEqual(storyJSON(saved[packRuntimeKey]), want) {
		t.Fatal("epoch reset touched other bindings, foreign fields or the input")
	}
}

func TestPackStateRulesMalformedRuntime(t *testing.T) {
	source := packRuleFixture(t, "a/~", `{"id":"one","once":true,"when":true,"do":[{"type":"notice","text":"once"}]},
		{"id":"two","when":true,"do":[{"type":"notice","text":"regular"}]}`)
	c := composePackState(storyFixture(t, packRuleCounter), []packDefinitionSource{source})
	active := packRuleSources{"a/~": {"pack", "a/~", 2}}
	saved := fields{"messageVariables": []byte(`{"dshgo":1}`)}
	for _, tc := range []struct{ raw, code string }{
		{`null`, "pack_runtime_shape"},
		{`{"v":1,"bindings":null}`, "pack_runtime_shape"},
		{`{"v":1,"bindings":{"a/~":{"installedPackId":"other","onceEpoch":1}}}`, "pack_runtime_identity"},
		{`{"v":1,"bindings":{"a/~":{"installedPackId":"pack","onceEpoch":3}}}`, "pack_runtime_identity"},
		{`{"v":1,"bindings":{"a/~":{"installedPackId":"pack","onceEpoch":2.0}}}`, "pack_runtime_identity"},
		{`{"v":1,"bindings":{"a/~":{"installedPackId":"pack","onceEpoch":-1}}}`, "pack_runtime_identity"},
		{`{"v":1,"bindings":{"a/~":{"installedPackId":"pack","onceEpoch":2,"rules":null}}}`, "pack_runtime_rules"},
		{`{"v":1,"bindings":{"a/~":{"installedPackId":"pack","onceEpoch":2,"rules":["one","one"]}}}`, "pack_runtime_rules"},
		{`{"v":1,"bindings":{"a/~":{"installedPackId":"pack","onceEpoch":2,"rules":["one",null]}}}`, "pack_runtime_rules"},
	} {
		saved[packRuntimeKey] = []byte(tc.raw)
		r := startPackStateSession(c, active, saved).finish(true)
		if !r.Applied || r.Changed || r.RuntimeExists || r.PackRuntime != nil || !sessionHas(r, tc.code) ||
			len(r.Effects) != 1 || r.Effects[0].(storyObject)["text"] != "regular" ||
			r.Receipts[0].(storyObject)["status"] != "runtime_error" || string(saved[packRuntimeKey]) != tc.raw {
			t.Fatal("malformed ledger affected the wrong rule", tc.code)
		}
		if tc.code == "pack_runtime_rules" && r.Issues[0].(storyObject)["path"] != "/dshgoPackRuntime/bindings/a~1~0/rules" {
			t.Fatal("lost escaped binding path")
		}
	}
	saved[packRuntimeKey] = []byte(`{"v":1,"bindings":{"a/~":{"installedPackId":"pack","onceEpoch":1,"rules":null}}}`)
	r := startPackStateSession(c, active, saved).finish(true)
	if !r.Changed || r.RuntimeExists || r.PackRuntime == nil || len(r.Effects) != 2 {
		t.Fatal("a successful effect alone must advance the pack epoch")
	}
}

func TestPackStateRulesAcceptance(t *testing.T) {
	host := storyFixture(t, packRuleCounter)
	active := packRuleSources{"a": {"pack", "a", 2}}
	saved := fields{"messageVariables": []byte(`{"dshgo":1}`),
		packRuntimeKey: []byte(`{"v":1,"bindings":{"a":{"installedPackId":"pack","onceEpoch":1,"rules":["old"]}}}`)}
	finish := func(value string) stateResult {
		source := packRuleFixture(t, "a", `{"id":"new","once":true,"when":true,"do":[
			{"type":"state","ops":[{"op":"set","path":"","value":`+value+`,"why":"set"}]}]}`)
		c := composePackState(host, []packDefinitionSource{source})
		return startPackStateSession(c, active, saved).finish(true)
	}
	if r := finish(`"invalid"`); !r.Applied || r.Changed || r.PackRuntime != nil || r.Receipts[0].(storyObject)["consumedOnce"] != false {
		t.Fatal("a rejected write cleared the old epoch")
	}
	if r := finish("1"); !r.Changed || len(r.Changes) != 0 || r.PackRuntime == nil || r.Receipts[0].(storyObject)["consumedOnce"] != true {
		t.Fatal("a successful no-op must still consume once")
	}
	actions := make([]any, 256)
	for i := range actions {
		actions[i] = storyObject{"type": "notice", "text": "first"}
	}
	host["state"].(storyObject)["rules"] = []any{storyObject{"when": true, "do": actions}}
	if r := finish("2"); r.PackRuntime != nil || !sessionHas(r, "rule_actions_limit") || !stateEqual(r.Value, 1) {
		t.Fatal("the pack received an independent action budget")
	}
}

func TestPackStateRulesWorldCandidates(t *testing.T) {
	source := packRuleFixture(t, "a", `{"id":"same","once":true,"when":true,"do":[{"type":"notice","text":"one"}]}`)
	c := composePackState(storyFixture(t, packRuleCounter), []packDefinitionSource{source})
	active := packRuleSources{"a": {"pack", "a", 1}}
	saved := fields{packRuntimeKey: []byte(`{"v":1,"bindings":{"a":{"installedPackId":"pack","onceEpoch":1,
		"rules":["before"],"events":{"once":["kept"]}}}}`)}
	// Two prospective continuations share the parent and declaration, but
	// each sees the world timers computed for its own physical branch.
	for _, n := range []int{2, 5} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			s := startPackStateSession(c, active, saved)
			in, book := packWorldFixture(t, "1", 1, n, "key", saved[packRuntimeKey])
			scan, err := in.evaluate(t.Context(), []worldBook{book})
			if err != nil || scan.state.packRuntime == nil {
				t.Fatal("missing world candidate", err)
			}
			before := bytes.Clone(scan.state.packRuntime)
			s.adoptPackWorld(&scan.state)
			r := s.finish(true)
			want := storyJSON(before).(storyObject)
			want["bindings"].(storyObject)["a"].(storyObject)["rules"] = []any{"before", "same"}
			if !stateEqual(storyJSON(r.PackRuntime), want) || !bytes.Equal(scan.state.packRuntime, before) ||
				bytes.Contains(saved[packRuntimeKey], []byte("same")) {
				t.Fatal("rule and WI candidates were not isolated")
			}
		})
	}
}

func TestPackStateRulesPending(t *testing.T) {
	source := packRuleFixture(t, "a", `{"when":true,"do":[{"type":"prompt","text":"missing identity"}]},
		{"id":"","once":true,"when":true,"do":[{"type":"prompt","text":"literal {{user}}"}]}`)
	c := composePackState(storyFixture(t, packRuleCounter), []packDefinitionSource{source})
	active := packRuleSources{"a": {"pack", "a", 1}}
	r := startPackStateSession(c, active, nil).finish(true)
	if !sessionHas(r, "rule_source_id") || len(r.Effects) != 1 || r.RuntimeExists ||
		!stateEqual(r.Effects[0], storyObject{"type": "prompt", "text": "literal {{user}}", "source": "rules",
			"ruleId": "id:", "localId": "", "executionSource": active["a"].identity(), "sourceIndex": 1, "actionIndex": 0}) {
		t.Fatal("wrong source-local identity or prompt")
	}
	saved := fields{}
	saveStateResult(saved, r, "turn")
	ledger := storyJSON(saved["dshgoStateRuntime"]).(storyObject)
	prompt := ledger["pendingPrompts"].([]any)[0].(storyObject)
	if prompt["id"] != "turn:effect:0" || prompt["localId"] != "" || prompt["text"] != "literal {{user}}" {
		t.Fatal("lost effect identity")
	}
	b := PackBinding{BindingID: "a", PackRef: PackRef{"pack", "2"}, OnceEpoch: 1, Enabled: true}
	allow := func(b PackBinding, eligible, available bool) bool {
		var sources []packDefinitionSource
		if eligible {
			sources = []packDefinitionSource{{bindingID: b.BindingID}}
		}
		packs := directorPacks{{Bindings: []PackBinding{b}}}
		if !available {
			packs[0].Issues = []storyObject{{"code": "version_unavailable", "bindingId": b.BindingID}}
		}
		s := &stateSession{active: activePackRules(packs, sources)}
		return s.acceptsPrompt(prompt)
	}
	if !allow(b, true, true) || allow(b, false, true) || allow(b, true, false) {
		t.Fatal("active source must determine delivery even when the original rule was removed")
	}
	for _, change := range []func(*PackBinding){
		func(b *PackBinding) { b.Enabled = false }, func(b *PackBinding) { b.Removed = true },
		func(b *PackBinding) { b.OnceEpoch++ }, func(b *PackBinding) { b.PackRef.InstalledPackID = "wrong" },
		func(b *PackBinding) { b.BindingID = "b" },
	} {
		other := b
		change(&other)
		if allow(other, true, true) {
			t.Fatal("offered a prompt outside its source")
		}
	}
	var plain stateSession
	if !plain.acceptsPrompt(storyObject{}) || !plain.acceptsPrompt(storyObject{"executionSource": storyObject{"kind": "legacy"}}) ||
		plain.acceptsPrompt(prompt) || len(plain.Issues) != 0 {
		t.Fatal("legacy prompt behavior changed")
	}
	for _, epoch := range []any{-1, nil, "1", json.Number("1.0")} {
		bad := active["a"].identity()
		bad["onceEpoch"] = epoch
		s := &stateSession{active: active}
		if s.acceptsPrompt(storyObject{"executionSource": bad}) || !sessionHas(s.stateResult, "state_prompt_source") {
			t.Fatal("accepted malformed source")
		}
	}
}
