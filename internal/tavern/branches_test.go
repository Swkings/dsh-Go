package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestBranches(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(sheet))
	if err != nil {
		t.Fatal(err)
	}
	const document = `{"user_name":"Traveler","vendor":"header"}
{"name":"Bird","mes":"Hello Alice","swipes":["Hello {{user}}","Other","Other"],"swipe_id":0,"swipe_info":[{},{"vendor":7},{"extra":{"mood":1}}]}
{"mes":"hidden","is_system":true}
{"name":"Traveler","mes":"Continue","is_user":true}
{"name":"Bird","mes":"First"}
{"name":"Traveler","mes":"Following","is_user":true}
`
	chat, err := lib.New(card.ID, "", document)
	if err != nil {
		t.Fatal(err)
	}
	if len(chat.Messages) != 4 || len(chat.Branches[0].Choices) != 3 {
		t.Fatal("hidden or duplicate swipe projection")
	}
	if !slices.Equal(speakers(chat), []string{"Bird", "Traveler", "Bird", "Traveler"}) {
		t.Fatal("imported speakers", speakers(chat))
	}
	change := func(target int, op, value string) Chat {
		t.Helper()
		next, err := lib.Change(card.ID, chat.ID, target, op, value)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	root := chat.Branches[0].Choices[0].Node
	other := chat.Branches[0].Choices[2].Node
	if next := change(other, "select", ""); len(next.Messages) != 1 {
		t.Fatal("unrelated descendants inherited")
	}
	change(other, "name", " west ")
	change(other, "edit", "Edited")
	data, err := lib.Export(card.ID, chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"vendor":"header"`, `"swipe_id":2`, `"branchName":"west"`, `"vendor":7`, `"mood":1`, "Hello {{user}}"} {
		if !bytes.Contains(data, []byte(field)) {
			t.Fatal("metadata lost", field)
		}
	}
	clone, err := lib.New(card.ID, "", string(data))
	if err != nil || clone.Messages[0].Content != "Edited" || clone.Branches[0].Choices[2].Label != "west" {
		t.Fatal("selected occurrence changed", err)
	}
	chat = change(root, "select", "")
	if len(chat.Messages) != 4 || chat.Messages[0].Content != "Hello Alice" {
		t.Fatal("original descendants not restored")
	}
	first := chat.Branches[2].Node
	path := change(first, "branch", "Fresh")
	if len(path.Messages) != 3 || path.Messages[2].Content != "Fresh" {
		t.Fatal("new branch did not stop at the alternate reply")
	}
	change(other, "select", "")
	if next := change(root, "select", ""); len(next.Messages) != 3 || next.Messages[2].Content != "Fresh" {
		t.Fatal("new path forgotten")
	}
	change(first, "select", "")
	reopened := Library{dir: lib.dir}
	next, err := reopened.Open(card.ID, chat.ID)
	if err != nil || len(next.Messages) != 4 || next.Messages[3].Content != "Following" {
		t.Fatal("choice lost on reopen", err)
	}
	if raw, err := lib.Original(card.ID, chat.ID); err != nil || string(raw) != document {
		t.Fatal("original import was mutated", err)
	}
	if _, err = lib.Change(card.ID, chat.ID, -1, "select", ""); !errors.Is(err, errNode) {
		t.Fatal("invalid branch accepted")
	}
}

func speakers(chat Chat) []string {
	names := make([]string, len(chat.Branches))
	for i, row := range chat.Branches {
		names[i] = row.Speaker
	}
	return names
}

func TestRegenerate(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(sheet))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "", `{"user_name":"Traveler"}
{"mes":"User","is_user":true}
{"mes":"Obsolete"}
{"mes":"Later","is_user":true}
`)
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Messages []Message }
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) != 2 ||
			body.Messages[1].Content != "User" || !strings.Contains(body.Messages[0].Content, "船长") {
			t.Error("inactive context reached provider")
		}
		if _, err := lib.Change(card.ID, chat.ID, 1, "edit", "changed"); err == nil {
			t.Error("chat changed mid-generation")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"Alternative"}}]}`)
	}))
	defer model.Close()
	channel := Channel{Endpoint: model.URL, Model: "local"}
	reply := chat.Branches[1].Node
	next, err := lib.Regenerate(t.Context(), card.ID, chat.ID, reply, channel, Channel{}, func(string) {})
	if err != nil || len(next.Messages) != 2 || next.Messages[1].Content != "Alternative" || len(next.Branches[1].Choices) != 2 {
		t.Fatal("new candidate missing", err)
	}
	if _, err = lib.Regenerate(t.Context(), card.ID, chat.ID, reply, channel, Channel{}, func(string) {}); !errors.Is(err, errNode) {
		t.Fatal("stale target accepted")
	}
	previous, err := lib.Change(card.ID, chat.ID, reply, "select", "")
	if err != nil || len(previous.Messages) != 3 || previous.Messages[2].Content != "Later" {
		t.Fatal("old continuation missing", err)
	}
}
