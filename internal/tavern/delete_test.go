package tavern

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const deleteHistory = `{"user_name":"Traveler","vendor":"kept"}
{"mes":"root","name":"Guest","is_user":true}
{"mes":"remove me","swipe_id":1,"swipes":["first","remove me","next"],"swipe_info":[{"seq":1},{"seq":2},{"seq":3}],"variables":[1,"removed variable",3,{"tail":4}]}
{"mes":"hidden child","is_system":true}
{"mes":"remembered","name":"Bird","extra":{"type":"narrator","dshgo":{"branchName":"scene","tavernState":{"variables":{"x":"leaf"}}}}}
`

func selectedNodes(c Chat) []int {
	ids := make([]int, len(c.Branches))
	for i, b := range c.Branches {
		ids[i] = b.Node
	}
	return ids
}

// Undo restores the content but publishes a new version of the tree.
func restoredChat(t *testing.T, lib *Library, card string, original Chat) Chat {
	t.Helper()
	path, err := lib.path(card, original.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path + ".tree")
	if err != nil {
		t.Fatal(err)
	}
	original.UpdatedAt = info.ModTime().UnixMilli()
	return original
}

func TestDeleteFromRestore(t *testing.T) {
	lib, card, c := searchChat(t, deleteHistory)
	d, err := lib.DeleteFrom(card, c.ID, 3)
	if err != nil || d.Token == "" || !slices.Equal(selectedNodes(d.Chat), []int{1, 4}) {
		t.Fatal(err, d.Chat)
	}
	if choices := d.Chat.Branches[1].Choices; len(choices) != 2 || choices[0].Node != 2 || choices[1].Node != 4 {
		t.Fatal(choices)
	}
	for _, text := range []string{"remove me", "remembered"} {
		if hits, err := lib.Search(card, c.ID, text); err != nil || len(hits) > 0 {
			t.Fatal(err, hits)
		}
	}
	for _, id := range []int{0, 3, 5, 6, 7} {
		if _, err = lib.Change(card, c.ID, id, "select", ""); !errors.Is(err, errNode) {
			t.Fatal("selected invalid slot", id, err)
		}
		if _, err = lib.DeleteMessage(card, c.ID, id); !errors.Is(err, errNode) {
			t.Fatal("removed invalid slot", id, err)
		}
		if _, err = lib.DeleteFrom(card, c.ID, id); !errors.Is(err, errNode) {
			t.Fatal("deleted invalid subtree", id, err)
		}
	}
	exported, err := lib.Export(card, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"remove me", "remembered", "hidden child", "removed variable", `"seq":2`, d.Token} {
		if bytes.Contains(exported, []byte(text)) {
			t.Fatal("deleted content leaked", text)
		}
	}
	if !bytes.Contains(exported, []byte(`"swipe_id":1`)) || !bytes.Contains(exported, []byte(`"seq":3`)) ||
		!bytes.Contains(exported, []byte(`"variables":[1,3,{"tail":4}]`)) {
		t.Fatal("lost surviving swipe metadata")
	}
	if original, err := lib.Original(card, c.ID); err != nil || string(original) != deleteHistory {
		t.Fatal("changed imported original", err)
	}
	reopened := Library{dir: lib.dir}
	if saved, err := reopened.Open(card, c.ID); err != nil || !reflect.DeepEqual(saved, d.Chat) {
		t.Fatal("deletion lost on reopen", err)
	}
	if _, err = reopened.UndoDeleteFrom(card, c.ID, d.Token); !errors.Is(err, errDeletionUnavailable) {
		t.Fatal("token survived reopening", err)
	}
	if _, err = lib.UndoDeleteFrom(card, "OTHER", d.Token); !errors.Is(err, errDeletionUnavailable) {
		t.Fatal("token crossed chats", err)
	}
	if _, err = lib.SetPrompts(card, c.ID, PromptChoice{Persona: Persona{Name: "New"}}); err != nil {
		t.Fatal(err)
	}
	restored, err := lib.UndoDeleteFrom(card, c.ID, d.Token)
	c.User = "New"
	if err != nil || !reflect.DeepEqual(restoredChat(t, lib, card, c), restored) || !restored.Branches[2].Narrator {
		t.Fatal("old selection or metadata lost", err, restored)
	}
	if raw, err := lib.Export(card, c.ID); err != nil || !bytes.Contains(raw, []byte(`"variables":[1,"removed variable",3,{"tail":4}]`)) {
		t.Fatal("lost restored message variables", err)
	}
	if _, err = lib.UndoDeleteFrom(card, c.ID, d.Token); !errors.Is(err, errDeletionUnavailable) {
		t.Fatal("reused token", err)
	}
	if hits, err := lib.Search(card, c.ID, "remembered"); err != nil || len(hits) != 1 || hits[0].Node != 6 {
		t.Fatal(err, hits)
	}
}

func TestDeleteFromInactive(t *testing.T) {
	lib, card, c := searchChat(t, "{}\n"+`{"mes":"left","swipes":["left","right"]}
{"mes":"end","swipes":["prev","end"],"swipe_id":1}
{"mes":"last"}
`)
	if _, err := lib.Change(card, c.ID, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	d, err := lib.DeleteFrom(card, c.ID, 4)
	if err != nil || !slices.Equal(selectedNodes(d.Chat), []int{2}) {
		t.Fatal(err, d.Chat)
	}
	path, _ := lib.path(card, c.ID)
	if tr, err := readTree(path); err != nil || tr[1].Next != 3 {
		t.Fatal("missing previous sibling on inactive path", err)
	}
	if got, err := lib.UndoDeleteFrom(card, c.ID, d.Token); err != nil || !slices.Equal(selectedNodes(got), []int{2}) {
		t.Fatal(err, got)
	}
	if got, err := lib.Change(card, c.ID, 1, "select", ""); err != nil || !reflect.DeepEqual(got, restoredChat(t, lib, card, c)) {
		t.Fatal("inactive selection lost", err, got)
	}
}

func TestDeleteFromPreservesNewerChoices(t *testing.T) {
	for _, op := range []string{"edit", "branch", "select", "delete"} {
		t.Run(op, func(t *testing.T) {
			lib, card, c := searchChat(t, deleteHistory)
			d, err := lib.DeleteFrom(card, c.ID, 3)
			if err != nil {
				t.Fatal(err)
			}
			var next Chat
			switch op {
			case "select":
				if _, err = lib.Change(card, c.ID, 2, "select", ""); err != nil {
					t.Fatal(err)
				}
				next, err = lib.Change(card, c.ID, 4, "select", "")
			case "delete":
				next, err = lib.DeleteMessage(card, c.ID, 4)
			default:
				next, err = lib.Change(card, c.ID, 4, op, "newer")
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := lib.UndoDeleteFrom(card, c.ID, d.Token)
			if err != nil || !slices.Equal(selectedNodes(next), selectedNodes(got)) || !slices.Equal(next.Messages, got.Messages) {
				t.Fatal("overwrote newer work", err, got)
			}
			if op == "branch" && got.Branches[1].Node != 7 {
				t.Fatal("reused deleted index")
			}
			got, err = lib.Change(card, c.ID, 3, "select", "")
			if err != nil || !slices.Equal(selectedNodes(got), []int{1, 3, 6}) {
				t.Fatal("lost inactive path", err, got)
			}
		})
	}
}

func TestDeleteFromNested(t *testing.T) {
	lib, card, c := searchChat(t, deleteHistory)
	child, err := lib.DeleteFrom(card, c.ID, 5)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := lib.DeleteFrom(card, c.ID, 1)
	if err != nil || len(parent.Chat.Messages) > 0 {
		t.Fatal(err)
	}
	if _, err = lib.UndoDeleteFrom(card, c.ID, child.Token); !errors.Is(err, errDeletionUnavailable) {
		t.Fatal(err)
	}
	if reopened, err := lib.Open(card, c.ID); err != nil || reopened.UndoToken != parent.Token {
		t.Fatal("expected latest undo on reopen", err)
	}
	if restored, err := lib.UndoDeleteFrom(card, c.ID, parent.Token); err != nil || restored.UndoToken != child.Token {
		t.Fatal("expected earlier undo after parent restored", err)
	}
	got, err := lib.UndoDeleteFrom(card, c.ID, child.Token)
	if err != nil || got.UndoToken != "" || !slices.Equal(selectedNodes(got), []int{1, 3}) {
		t.Fatal(err, got)
	}
	if reopened, err := lib.Open(card, c.ID); err != nil || reopened.UndoToken != "" {
		t.Fatal(err)
	}
	got, err = lib.Change(card, c.ID, 6, "select", "")
	if err != nil || !reflect.DeepEqual(got, restoredChat(t, lib, card, c)) {
		t.Fatal(err, got)
	}
}

func TestDeleteMessagePromotesChildren(t *testing.T) {
	for _, pending := range []bool{false, true} {
		lib, card, c := searchChat(t, deleteHistory)
		path, _ := lib.path(card, c.ID)
		tr, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		tr[3].World = &worldState{Timed: encoded(map[string]int{"sticky": 42})}
		if err = save(path+".tree", encoded(tr)); err != nil {
			t.Fatal(err)
		}
		var d Deletion
		if pending {
			d, err = lib.DeleteFrom(card, c.ID, 5)
			if err != nil {
				t.Fatal(err)
			}
		}
		got, err := lib.DeleteMessage(card, c.ID, 3)
		if err != nil {
			t.Fatal(err)
		}
		if pending {
			got, err = lib.UndoDeleteFrom(card, c.ID, d.Token)
			if err != nil || !slices.Equal(selectedNodes(got), []int{1}) {
				t.Fatal("overwrote newer stop", err, got)
			}
			got, err = lib.Change(card, c.ID, 6, "select", "")
		}
		if err != nil || !slices.Equal(selectedNodes(got), []int{1, 6}) || got.Branches[1].Choices[0].Label != "scene" {
			t.Fatal(err, got)
		}
		tr, err = readTree(path)
		if err != nil || tr[5].Parent != 1 || tr[5].visible() || tr[6].Parent != 5 || tr[5].World == nil || string(tr[5].World.Timed) != `{"sticky":42}` {
			t.Fatal("lost hidden child or inherited world state", err)
		}
		data, err := lib.Export(card, c.ID)
		if err != nil || !bytes.Contains(data, []byte(`"is_system":true`)) || !bytes.Contains(data, []byte(`"x":"leaf"`)) || bytes.Contains(data, []byte("remove me")) {
			t.Fatal("bad active path export", err)
		}
		got, err = lib.DeleteMessage(card, c.ID, 5)
		if err != nil || !slices.Equal(selectedNodes(got), []int{1, 6}) || len(got.Branches[1].Choices) != 3 {
			t.Fatal(err, got)
		}
		got, err = lib.DeleteMessage(card, c.ID, 6)
		if err != nil || !slices.Equal(selectedNodes(got), []int{1}) || len(got.Continuations) != 2 {
			t.Fatal("selected another sibling", err, got)
		}
		got, err = lib.DeleteMessage(card, c.ID, 1)
		if err != nil || len(got.Messages) != 0 || len(got.Continuations) != 2 {
			t.Fatal("lost promoted roots", err, got)
		}
	}
}

func TestDeleteFromBusyAndAppend(t *testing.T) {
	lib, card, c := searchChat(t, deleteHistory)
	d, err := lib.DeleteFrom(card, c.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, one := lib.DeleteMessage(card, c.ID, 1)
		_, more := lib.DeleteFrom(card, c.ID, 4)
		_, undo := lib.UndoDeleteFrom(card, c.ID, d.Token)
		for _, err := range []error{one, more, undo} {
			if err == nil || err.Error() != "tavern/chat-busy" {
				t.Error("accepted mid-turn mutation", err)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"response"}}]}`)
	}))
	defer model.Close()
	if _, err = lib.Generate(t.Context(), card, c.ID, "new", Channel{Endpoint: model.URL, Model: "local"}, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	got, err := lib.UndoDeleteFrom(card, c.ID, d.Token)
	if err != nil || !slices.Equal(selectedNodes(got), []int{1, 4, 7, 8}) {
		t.Fatal(err, got)
	}
}

func TestDeleteFromRollback(t *testing.T) {
	lib, card, c := searchChat(t, deleteHistory)
	d, err := lib.DeleteFrom(card, c.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(lib.dir, card, "card")
	if err = os.Rename(file, file+".away"); err != nil {
		t.Fatal(err)
	}
	if _, err = lib.UndoDeleteFrom(card, c.ID, d.Token); err == nil {
		t.Fatal("succeeded without view")
	}
	if err = os.Rename(file+".away", file); err != nil {
		t.Fatal(err)
	}
	got, err := lib.UndoDeleteFrom(card, c.ID, d.Token)
	if err != nil || !reflect.DeepEqual(got, restoredChat(t, lib, card, c)) {
		t.Fatal("failed undo consumed token", err, got)
	}
}

func TestDeleteFromLongPath(t *testing.T) {
	lib, card, c := searchChat(t, "{}\n"+strings.Repeat("{\"mes\":\"line\"}\n", 1200))
	d, err := lib.DeleteFrom(card, c.ID, 1)
	if err != nil || len(d.Chat.Messages) != 0 {
		t.Fatal(err)
	}
	got, err := lib.UndoDeleteFrom(card, c.ID, d.Token)
	if err != nil || len(got.Messages) != 1200 {
		t.Fatal(err)
	}
}
