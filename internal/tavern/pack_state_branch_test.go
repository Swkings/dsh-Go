package tavern

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func packBranchHost(t *testing.T) (*Library, string, string) {
	t.Helper()
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	host, err := l.Import([]byte(`{"name":"Captain","first_mes":"Welcome","alternate_greetings":["Ashore"]}`))
	if err != nil {
		t.Fatal(err)
	}
	binding := addBound(t, l, PackTarget{Kind: "character", CardID: host.ID}, installStatePack(t, l, "harbor"))
	return l, host.ID, binding
}

func packBranchModel(t *testing.T, cargo int, pending bool) Channel {
	t.Helper()
	want := 0
	if pending {
		want = 1
	}
	return directorMain(t, func(w http.ResponseWriter, rows []Message) {
		body := string(encoded(rows))
		if !strings.Contains(body, fmt.Sprintf("cargo %d", cargo)) || strings.Contains(body, "hidden-route") ||
			strings.Count(body, "next cargo turn") != want {
			t.Error("model received the wrong branch summary or prompt")
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Ready"},"finish_reason":"stop"}]}`)
	})
}

// The numeric state alone cannot distinguish two sibling replies that each
// legitimately ran the same once rule. Keep track of the pending effect id.
func checkPackBranch(t *testing.T, l *Library, host, id, binding string, node, cargo int, pending bool) string {
	t.Helper()
	v := stateRead(t, l, host, id)
	values, _ := v.Values.(storyObject)
	if v.NodeID != node || v.Legacy || !v.ValueExists || !v.Initialized || v.Writable != (node != 0) || !stateEqual(values["cargo"], cargo) {
		t.Fatalf("expected saved cargo %d at node %d, got node %d, initialized %t", cargo, node, v.NodeID, v.Initialized)
	}
	saved, _ := storyBranch(t, l, host, id)
	rules, fired := stateLookup(storyJSON(saved[packRuntimeKey]), []string{"bindings", binding, "rules"})
	if saved[packConfigKey] == nil || fired != (cargo == 3) || fired && !stateEqual(rules, []any{"dock"}) {
		t.Fatal("lost configuration or once ledger")
	}
	runtime, _ := storyJSON(saved["dshgoStateRuntime"]).(storyObject)
	prompts := packRows(runtime["pendingPrompts"])
	if !pending {
		if len(prompts) != 0 {
			t.Fatal("unexpected prompt")
		}
		return ""
	}
	if len(prompts) != 1 || prompts[0]["localId"] != "dock" || prompts[0]["text"] != "next cargo turn" {
		t.Fatal("missing or repeated prompt")
	}
	effect, _ := prompts[0]["id"].(string)
	if effect == "" {
		t.Fatal("missing effect identity")
	}
	return effect
}

func TestPackStateGroupWithoutGreeting(t *testing.T) {
	l, host, binding := packBranchHost(t)
	chat := initialStateGroup(t, l, host, counterCard, false)
	actor := chat.Group.Members[0].CharacterID
	if actor == host || len(chat.Branches) != 0 {
		t.Fatal("expected an empty group with a non-speaking host")
	}
	// The speaking member has a different card schema and its own binding.
	addBound(t, l, PackTarget{Kind: "character", CardID: actor}, installStatePack(t, l, "crew"))
	checkPackBranch(t, l, host, chat.ID, binding, 0, 1, false)
	send := func(cargo int, pending bool) int {
		t.Helper()
		reply, err := l.GroupSend(t.Context(), host, chat.ID, "", actor, packBranchModel(t, cargo, pending), Channel{}, func(GroupProgress) {})
		if err != nil || len(reply.Branches) == 0 || reply.Branches[len(reply.Branches)-1].SpeakerID != actor {
			t.Fatal("failed to generate the chosen member's reply", err)
		}
		return reply.Branches[len(reply.Branches)-1].Node
	}
	first := send(1, false)
	prompt := checkPackBranch(t, l, host, chat.ID, binding, first, 3, true)
	deleted, err := l.DeleteFrom(host, chat.ID, first)
	if err != nil {
		t.Fatal(err)
	}
	checkPackBranch(t, l, host, chat.ID, binding, 0, 1, false)
	if _, err := l.UndoDeleteFrom(host, chat.ID, deleted.Token); err != nil {
		t.Fatal(err)
	}
	if checkPackBranch(t, l, host, chat.ID, binding, first, 3, true) != prompt {
		t.Fatal("undo minted a new pending effect")
	}
	retry, err := l.GroupRegenerate(t.Context(), host, chat.ID, first, packBranchModel(t, 1, false), Channel{}, func(string) {})
	if err != nil || len(retry.Branches) != 1 || retry.Branches[0].SpeakerID != actor {
		t.Fatal("could not regenerate the first group reply", err)
	}
	if checkPackBranch(t, l, host, chat.ID, binding, retry.Branches[0].Node, 3, true) == prompt {
		t.Fatal("group regeneration did not start at the initial state")
	}
	checkPackBranch(t, l, host, chat.ID, binding, send(3, true), 3, false)
}

func TestPackStateAlternateGreetingAndRegeneration(t *testing.T) {
	l, host, binding := packBranchHost(t)
	chat, err := l.New(host, "Guest", "")
	if err != nil || len(chat.Branches) != 1 || len(chat.Branches[0].Choices) != 2 {
		t.Fatal("greeting alternatives missing", err)
	}
	id := chat.ID
	greeting, other := chat.Branches[0].Node, chat.Branches[0].Choices[1].Node
	selectNode := func(node int) {
		t.Helper()
		if _, err := l.Change(host, id, node, "select", ""); err != nil {
			t.Fatal(err)
		}
	}
	send := func(cargo int, pending bool) int {
		t.Helper()
		reply, err := l.Generate(t.Context(), host, id, "sail", packBranchModel(t, cargo, pending), Channel{}, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		return reply.Branches[len(reply.Branches)-1].Node
	}
	checkPackBranch(t, l, host, id, binding, greeting, 1, false)
	first := send(1, false)
	original := checkPackBranch(t, l, host, id, binding, first, 3, true)
	retry, err := l.Regenerate(t.Context(), host, id, first, packBranchModel(t, 1, false), Channel{}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	replacement := retry.Branches[len(retry.Branches)-1].Node
	if checkPackBranch(t, l, host, id, binding, replacement, 3, true) == original {
		t.Fatal("regeneration borrowed its sibling's effect")
	}
	last := send(3, true)
	checkPackBranch(t, l, host, id, binding, last, 3, false)
	selectNode(other)
	checkPackBranch(t, l, host, id, binding, other, 1, false)
	checkPackBranch(t, l, host, id, binding, send(1, false), 3, true)
	selectNode(greeting)
	checkPackBranch(t, l, host, id, binding, last, 3, false)
	selectNode(first)
	if checkPackBranch(t, l, host, id, binding, first, 3, true) != original {
		t.Fatal("another branch consumed the original prompt")
	}
	// A sparse user message must keep its inherited checkpoint when a
	// single-message delete promotes it past the reply that produced it.
	manual, err := l.SendOnly(host, id, "keep")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.DeleteMessage(host, id, first); err != nil {
		t.Fatal(err)
	}
	promoted := manual.Branches[len(manual.Branches)-1].Node
	if checkPackBranch(t, l, host, id, binding, promoted, 3, true) != original {
		t.Fatal("promoted child lost the original prompt")
	}
	checkPackBranch(t, l, host, id, binding, send(3, true), 3, false)
}
