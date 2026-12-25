package tavern

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestJSONLSwipeVariablesBranchSelection(t *testing.T) {
	history := "{}\n" + `{"mes":"B","swipe_id":1,"swipes":["A","B"],"variables":[{"dshgo":{"ready":false}},{"dshgo":{"ready":true}},{"tail":7}],"extra":{"dshgo":{"tavernState":{"messageVariables":{"dshgo":{"ready":false}},"variables":{"other":1}}}}}`
	lib, card, id := directorLibrary(t, storyCard, history)
	path, err := lib.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string, full bool) {
		t.Helper()
		tree, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		leaf := tree.leaf()
		if v := string(tree.storyState(leaf)["messageVariables"]); v != want || tree[leaf].FullState != full {
			t.Fatalf("leaf %d has variables %q, full=%v", leaf, v, tree[leaf].FullState)
		}
		if full && string(tree[leaf].macroState()["variables"]) != `{"other":1}` {
			t.Fatal("lost chat variables")
		}
	}
	check(`{"dshgo":{"ready":true}}`, true)
	if _, err = lib.Change(card, id, 1, "select", ""); err != nil {
		t.Fatal(err)
	}
	check(`{"dshgo":{"ready":false}}`, false)
	if _, err = lib.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	check(`{"dshgo":{"ready":true}}`, true)
	if _, err = lib.DeleteFrom(card, id, 1); err != nil {
		t.Fatal(err)
	}
	raw, err := lib.Export(card, id)
	if err != nil || !bytes.Contains(raw, []byte(`"variables":[{"dshgo":{"ready":true}},{"tail":7}]`)) {
		t.Fatal(err, string(raw))
	}
	restored, err := parseTree(raw)
	if err != nil || string(restored.storyState(restored.leaf())["messageVariables"]) != `{"dshgo":{"ready":true}}` {
		t.Fatal("lost surviving slot", err)
	}
	if original, err := lib.Original(card, id); err != nil || string(original) != history {
		t.Fatal("original changed", err)
	}
}

func TestJSONLMessageVariablesNullAndPadding(t *testing.T) {
	for _, tc := range []struct{ name, marker, slot, want string }{
		{"explicit", "true", "null", "null"},
		{"missing", "false", "null", `{"prior":1}`},
		{"unknown", "null", "null", "null"},
		{"data", "false", `{"new":2}`, `{"new":2}`},
		{"short", "false", "", `{"prior":1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := "{}\n" + `{"mes":"only","variables":[` + tc.slot + `],"extra":{"dshgo":{"chatJsonl":{"version":1,"hasMessageVariables":` + tc.marker + `},"tavernState":{"messageVariables":{"prior":1}}}}}`
			tree, err := parseTree([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if got := string(tree[1].macroState()["messageVariables"]); got != tc.want {
					t.Fatalf("got %q want %q", got, tc.want)
				}
				exported := tree.jsonl()
				if !bytes.Contains(exported, []byte(`"hasMessageVariables":true`)) {
					t.Fatal("existing value marked absent", string(exported))
				}
				tree, err = parseTree(exported)
				if err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestJSONLMissingSlotSurvivesExportAndNewSibling(t *testing.T) {
	raw := "{}\n" + `{"mes":"C","swipes":["A","B","C"],"swipe_id":2,"variables":[null,null],"swipe_info":[{"extra":{"dshgo":{"chatJsonl":{"version":1,"hasMessageVariables":false}}}},{},{}],"extra":{"dshgo":{"tavernState":{}}}}`
	tree, err := parseTree([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !tree[3].FullState {
		t.Fatal("explicit empty snapshot should stop inheritance")
	}
	tree.append(0, messageRow("S", "D", false))
	// A tree save encodes a nil RawMessage slot as JSON null.
	if err = json.Unmarshal(encoded(tree), &tree); err != nil {
		t.Fatal(err)
	}
	for _, target := range []int{4, 1, 2, 3} {
		tree[0].Next = target
		tree, err = parseTree(tree.jsonl())
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range []string{"", "null", "", ""} {
			if got := string(tree[i+1].macroState()["messageVariables"]); got != want {
				t.Fatalf("selected=%d, swipe=%d got %q want %q", target, i+1, got, want)
			}
		}
	}
}
