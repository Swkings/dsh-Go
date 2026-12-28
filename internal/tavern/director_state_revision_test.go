package tavern

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDirectorPackStateRevision(t *testing.T) {
	l, card, binding := packBranchHost(t)
	chat, err := l.New(card, "小王", "")
	if err != nil {
		t.Fatal(err)
	}
	plan := func(tag, previous string) {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, err := io.ReadAll(r.Body)
			var req struct{ Messages []Message }
			var input directorInput
			if err != nil || json.Unmarshal(raw, &req) != nil || len(req.Messages) != 2 ||
				json.Unmarshal([]byte(req.Messages[1].Content), &input) != nil {
				t.Error("invalid director request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// Check the complete wire body, including fields not present in
			// directorInput. An eligibility hash does not authorize disclosure.
			for _, marker := range []string{"hidden-route", "private-detour", "next cargo turn", "go-state-v1-", binding} {
				if bytes.Contains(raw, []byte(marker)) {
					t.Error("private state reached the director request")
				}
			}
			if input.Previous != previous {
				t.Errorf("%s plan inherited the wrong notes", tag)
			}
			w.Header().Set("Content-Type", "application/json")
			directorSuccess(w, tag)
		}))
		defer server.Close()
		d, err := l.RunDirector(t.Context(), card, chat.ID, Channel{Endpoint: server.URL, Model: "planner"})
		if err != nil || d.Stale || d.Output == nil || d.Output.Notes != tag+" private notes" {
			t.Fatal("missing fresh plan", err)
		}
	}
	edit := func(node int, path, value string, stale bool) {
		t.Helper()
		before := stateRead(t, l, card, chat.ID)
		result, err := l.SetStateValue(card, chat.ID, before.Revision, path, value)
		if err != nil || !result.Applied || !result.Changed || before.NodeID != node || result.Snapshot.NodeID != node {
			t.Fatal("expected a state change on the same physical node", err)
		}
		d, err := l.Director(card, chat.ID)
		if err != nil || d.Output == nil || d.Stale != stale {
			t.Errorf("state edit on node %d at %s: want stale=%t, got %t, err=%v", node, path, stale, d.Stale, err)
		}
	}

	source := chat.Branches[0].Node
	plan("initial", "")
	edit(source, "/cargo", "7", true)
	plan("updated", "")
	// The once rule has fired. Only the hidden value changes here.
	edit(source, "/route", `"private-detour"`, true)
	plan("revised", "")

	// This change belongs to a new descendant. The plan's original
	// prefix is unchanged and its notes should still be usable.
	reply, err := l.Generate(t.Context(), card, chat.ID, "sail", storyModel(t, "stop"), Channel{}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	child := reply.Branches[len(reply.Branches)-1].Node
	if child == source {
		t.Fatal("missing descendant")
	}
	edit(child, "/cargo", "11", false)
	plan("later", "revised private notes")
}
