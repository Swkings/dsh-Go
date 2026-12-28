package tavern

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func packWorldFixture(t *testing.T, version string, epoch, count int, text string, saved json.RawMessage) (worldInput, worldBook) {
	t.Helper()
	content := "old"
	if version == "2" {
		content = "changed"
	}
	book, err := parseBook([]byte(`{"entries":{"original":{"uid":7,"key":["key"],
		"content":"@@keep_activate_after_match\n` + content + `","position":0,"sticky":"2","cooldown":"4"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	book.id, book.stName, book.Entries[0].uid = "book", "world", "uid"
	in := worldInput{Settings: defaultWorldSettings(), MaxContext: 100000,
		tokens: estimateWorldTokens, expand: func(s string) string { return s }, random: func() float64 { return 0 },
		Messages: make([]worldMessage, count), packRuntime: saved,
		packSources: map[[2]string]packWorldSource{{"book", "uid"}: {
			installedPackID: "pack", bindingID: "a", onceEpoch: epoch, packVersion: version,
			resourceLocalID: "lore", entryLocalID: "entry",
		}}}
	in.Messages[count-1].Text = text
	return in, book
}

// Dart WorldInfoEngine + mergeStatePackWorldInfo, including a content upgrade
// during a sticky interval and a rewind into the protected cooldown.
func TestPackWorldDartTimers(t *testing.T) {
	scan := func(saved json.RawMessage, version string, count int, text string, hits int) json.RawMessage {
		t.Helper()
		in, book := packWorldFixture(t, version, 1, count, text, saved)
		before := bytes.Clone(saved)
		result, err := in.evaluate(t.Context(), []worldBook{book})
		if err != nil || len(result.hits) != hits || len(result.state.packIssues) != 0 || !bytes.Equal(saved, before) {
			t.Fatal("unexpected scan", count, len(result.hits), result.state.packIssues, err)
		}
		if string(result.state.Decorators) != "{}" || string(result.state.Timed) != `{"cooldown":{},"sticky":{}}` {
			t.Fatal("pack timers entered ST state")
		}
		if result.state.packRuntime == nil {
			return saved
		}
		return result.state.packRuntime
	}
	check := func(raw json.RawMessage, entry string) {
		t.Helper()
		want := `{"v":1,"bindings":{"a":{"installedPackId":"pack","onceEpoch":1,"worldInfo":{"entries":{"lore":{"entry":` + entry + `}}}}}}`
		if !stateEqual(storyJSON(raw), storyJSON([]byte(want))) {
			t.Fatalf("unexpected world entry %s", raw)
		}
	}
	first := scan(nil, "1", 2, "key", 1)
	check(first, `{"matches":1,"lastMessageCount":2,
		"sticky":{"start":2,"end":4,"protected":false,"triggeredHash":954852593205989,"triggeredVersion":"1","cooldownOnStickyEnd":"4"},
		"cooldown":{"start":2,"end":6,"protected":false,"triggeredHash":954852593205989,"triggeredVersion":"1"}}`)
	check(scan(first, "1", 2, "absent", 0), `{"matches":1,"lastMessageCount":2}`)
	twice := scan(first, "1", 3, "absent", 1)
	changed := scan(twice, "2", 3, "absent", 1)
	if !bytes.Equal(twice, changed) {
		t.Fatal("same-count admission changed a timer")
	}
	cooling := scan(changed, "2", 5, "absent", 0)
	check(cooling, `{"matches":2,"lastMessageCount":3,
		"cooldown":{"start":4,"end":8,"protected":true,"triggeredHash":954852593205989,"triggeredVersion":"1"}}`)
	if !bytes.Equal(cooling, scan(cooling, "2", 3, "absent", 0)) {
		t.Fatal("rewind cleared a protected timer")
	}
	check(scan(cooling, "2", 8, "absent", 1), `{"matches":3,"lastMessageCount":8,
		"sticky":{"start":8,"end":10,"protected":false,"triggeredHash":2794025975059997,"triggeredVersion":"2","cooldownOnStickyEnd":"4"},
		"cooldown":{"start":8,"end":12,"protected":false,"triggeredHash":2794025975059997,"triggeredVersion":"2"}}`)
}

func TestPackWorldIsolation(t *testing.T) {
	saved := json.RawMessage(`{"v":1,"bindings":{"a":{"installedPackId":"pack","onceEpoch":1,"rules":["old"],"events":{"once":["old"]},
		"foreign":9007199254740993,"worldInfo":{"entries":{"lore":{"entry":null}}}},"b":{"opaque":"keep"}}}`)
	for _, tc := range []struct{ raw, issue string }{
		{"null", "pack_runtime_shape"},
		{`{"v":1,"bindings":{"a":{"installedPackId":"pack","onceEpoch":2}}}`, "pack_runtime_identity"},
		{`{"v":1,"bindings":{"a":{"installedPackId":"other","onceEpoch":1}}}`, "pack_runtime_identity"},
		{string(saved), "pack_world_info_shape"},
	} {
		in, book := packWorldFixture(t, "1", 1, 2, "key", []byte(tc.raw))
		// A legacy book with the very same hash remains independent.
		legacy := book
		legacy.id = "legacy"
		result, err := in.evaluate(t.Context(), []worldBook{book, legacy})
		if err != nil || len(result.hits) != 1 || result.hits[0].bookID != "legacy" ||
			!slices.Equal(result.state.packIssues, []string{tc.issue}) || result.state.packRuntime != nil {
			t.Fatal("malformed carrier", result.state.packIssues, err)
		}
	}
	in, book := packWorldFixture(t, "2", 2, 2, "key", saved)
	in.DryRun = true
	dry, err := in.evaluate(t.Context(), []worldBook{book})
	if err != nil || len(dry.hits) != 1 || dry.state.packRuntime != nil {
		t.Fatal("dry run consumed an entry", err)
	}
	in.DryRun = false
	in.Settings.BudgetCap = 1
	miss, err := in.evaluate(t.Context(), []worldBook{book})
	if err != nil || len(miss.hits) != 0 || miss.state.packRuntime != nil {
		t.Fatal("budget rejection reset the epoch", err)
	}
	in.Settings.BudgetCap = 0
	fresh, err := in.evaluate(t.Context(), []worldBook{book})
	if err != nil || len(fresh.hits) != 1 {
		t.Fatal("new epoch blocked", err)
	}
	bindings := storyJSON(fresh.state.packRuntime).(storyObject)["bindings"].(storyObject)
	row := bindings["a"].(storyObject)
	if row["rules"] != nil || row["events"] != nil || row["onceEpoch"] != json.Number("2") ||
		row["foreign"] != json.Number("9007199254740993") || bindings["b"].(storyObject)["opaque"] != "keep" {
		t.Fatal("epoch reset changed unrelated state")
	}
	// A normal admission in the same epoch preserves both other domains.
	valid := bytes.Replace(saved, []byte(`"entry":null`), []byte(`"entry":{}`), 1)
	in, book = packWorldFixture(t, "1", 1, 2, "key", valid)
	result, err := in.evaluate(t.Context(), []worldBook{book})
	if err != nil || !bytes.Contains(result.state.packRuntime, []byte(`"rules":["old"]`)) ||
		!bytes.Contains(result.state.packRuntime, []byte(`"events":{"once":["old"]}`)) {
		t.Fatal("admission replaced rules or events", err)
	}
}
