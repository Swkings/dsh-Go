package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestTreeStoredPath(t *testing.T) {
	text := " \n{{incglobalvar::x}}**" + strings.Repeat("汉🐋", 40)
	doc := "{}\n" + `{"name":"Me","is_user":true,"send_date":1,"mes":` + string(encoded(text)) + `}
{"name":"Guide","is_system":true,"mes":"B","swipes":["A","B"],"swipe_id":1,"send_date":"2026-04-03T12:00:00Z","extra":{"dshgo":{"branchName":"east","chatJsonl":{"version":1,"speakerCharacterId":"card"}}}}
{"name":"Wind","mes":"Scene","extra":{"type":"narrator"}}`
	lib, card, c := searchChat(t, doc)
	path, _ := lib.path(card, c.ID)
	nodes, err := lib.Tree(card, c.ID)
	want := []TreeNode{
		{Node: 1, Role: "user", Speaker: "Me", Preview: string([]rune(text)[:64]), At: "1970-01-01T00:00:00.001Z", Current: true, SiblingCount: 1},
		{Node: 2, Parent: 1, Role: "character", Speaker: "Guide", Preview: "A", Hidden: true, SiblingCount: 2},
		{Node: 3, Parent: 1, Role: "character", Speaker: "Guide", SpeakerID: "card", Preview: "B", At: "2026-04-03T12:00:00Z", Current: true, Hidden: true, SiblingIndex: 1, SiblingCount: 2, Label: "east"},
		{Node: 4, Parent: 3, Role: "narrator", Speaker: "Wind", Preview: "Scene", Current: true, SiblingCount: 1},
	}
	if err != nil || !slices.Equal(nodes, want) {
		t.Fatal(err, nodes)
	}
	if _, err = os.Stat(path + ".tree"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("read published a new tree", err)
	}
	if v, err := lib.globalVars(); err != nil || len(v) != 0 {
		t.Fatal("read expanded macros", err)
	}
	if _, err = lib.Tree(card, "MISSING"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err = lib.Change(card, c.ID, 2, "name", "west"); err != nil {
		t.Fatal(err)
	}
	if got, err := lib.Change(card, c.ID, 2, "select", ""); err != nil || !slices.Equal(selectedNodes(got), []int{1}) {
		t.Fatal(err, got)
	}
	want[1].Label, want[1].Current, want[2].Current, want[3].Current = "west", true, false, false
	if nodes, err = lib.Tree(card, c.ID); err != nil || !slices.Equal(nodes, want) {
		t.Fatal(err, nodes)
	}
	if got, err := lib.SetHidden(card, c.ID, 2, false); err != nil || !slices.Equal(selectedNodes(got), []int{1, 2}) {
		t.Fatal(err, got)
	}
	if got, err := lib.Change(card, c.ID, 3, "select", ""); err != nil || !slices.Equal(selectedNodes(got), []int{1, 4}) {
		t.Fatal(err, got)
	}
}

func TestTreeUndoPreservesNewVisibility(t *testing.T) {
	lib, card, c := searchChat(t, deleteHistory)
	d, err := lib.DeleteFrom(card, c.ID, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{-1, 0, 3, 5, 6, 7} {
		if _, err = lib.SetHidden(card, c.ID, id, true); !errors.Is(err, errNode) {
			t.Fatal("changed missing message", id, err)
		}
	}
	nodes, err := lib.Tree(card, c.ID)
	if err != nil || len(nodes) != 3 || nodes[2].Node != 4 || nodes[2].SiblingIndex != 1 || nodes[2].SiblingCount != 2 {
		t.Fatal(err, nodes)
	}
	got, err := lib.SetHidden(card, c.ID, 4, true)
	if err != nil || got.UndoToken != d.Token || !slices.Equal(selectedNodes(got), []int{1}) {
		t.Fatal(err, got)
	}
	got, err = lib.UndoDeleteFrom(card, c.ID, d.Token)
	if err != nil || !slices.Equal(selectedNodes(got), []int{1}) {
		t.Fatal(err, got)
	}
	nodes, err = lib.Tree(card, c.ID)
	if err != nil || len(nodes) != 6 || !nodes[3].Current || !nodes[3].Hidden || nodes[2].Current || nodes[3].SiblingCount != 3 {
		t.Fatal(err, nodes)
	}
	if _, err = lib.DeleteFrom(card, c.ID, 1); err != nil {
		t.Fatal(err)
	}
	if empty, err := lib.Tree(card, c.ID); err != nil || empty == nil || len(empty) != 0 {
		t.Fatal(err, empty)
	}
}

func TestTreeJSONLSwipeVisibility(t *testing.T) {
	const doc = `{}
{"name":"Guide","mes":"same","swipes":["same","same","same"],"swipe_id":1,"swipe_info":[{"vendor":4},{"seq":2},{"extra":{"type":"narrator","dshgo":{"chatJsonl":{"version":1,"message":{"name":"Wind","is_system":true},"hidden":true,"text":"other","at":"2025-10-10T00:00:00Z","x":7}}}}]}
{"name":"Kept","mes":"system line","is_system":true,"extra":{"dshgo":{"chatJsonl":{"version":1,"role":"system","hidden":false}}}}`
	lib, card, c := searchChat(t, doc)
	nodes, err := lib.Tree(card, c.ID)
	if err != nil || !nodes[2].Hidden || nodes[2].Speaker != "Wind" || nodes[2].Role != "narrator" || nodes[2].Preview != "other" || nodes[3].Role != "system" || nodes[3].Hidden {
		t.Fatal(err, nodes)
	}
	for _, step := range []struct {
		target int
		hidden bool
	}{{1, true}, {2, true}, {3, false}, {4, true}, {4, false}, {2, false}} {
		got, err := lib.SetHidden(card, c.ID, step.target, step.hidden)
		if err != nil {
			t.Fatal(err)
		}
		nodes[step.target-1].Hidden = step.hidden
		if nodes[1].Hidden && len(got.Messages) > 0 || !nodes[1].Hidden && !slices.Equal(selectedNodes(got), []int{2}) {
			t.Fatal("system or hidden row exposed", got)
		}
		raw, err := lib.Export(card, c.ID)
		if err != nil || !bytes.Contains(raw, []byte(`"vendor":4`)) || !bytes.Contains(raw, []byte(`"x":7`)) {
			t.Fatal("lost extension", err)
		}
		copyChat, err := lib.New(card, "", string(raw))
		if err != nil {
			t.Fatal(err)
		}
		if copyNodes, err := lib.Tree(card, copyChat.ID); err != nil || !slices.Equal(nodes, copyNodes) {
			t.Fatalf("step %+v: %v\n%+v\n%+v", step, err, nodes, copyNodes)
		}
	}
	if raw, err := lib.Original(card, c.ID); err != nil || string(raw) != doc {
		t.Fatal("original changed", err)
	}
}

func TestTreeLegacySystem(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `UPDATE nodes SET role='system',hidden=1 WHERE id='b'`)
	lib := Library{dir: t.TempDir()}
	p, err := lib.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err = lib.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	card, id := legacyID("card", "card"), legacyID("chat", "story")
	chat, err := lib.SetHidden(card, id, 3, false)
	if err != nil || !slices.Equal(selectedNodes(chat), []int{1, 5}) {
		t.Fatal("system surfaced as assistant", err, chat)
	}
	nodes, err := lib.Tree(card, id)
	if err != nil || nodes[2].Role != "system" || nodes[2].Hidden || !nodes[2].Current {
		t.Fatal(err, nodes)
	}
	raw, err := lib.Export(card, id)
	if err != nil || !bytes.Contains(raw, []byte(`"role":"system"`)) || !bytes.Contains(raw, []byte(`"is_system":true`)) {
		t.Fatal(err)
	}
}

func TestTreeWhileGenerating(t *testing.T) {
	lib, card, c := searchChat(t, `{}
{"mes":"private"}
{"mes":"public","is_user":true}
{"mes":"internal","extra":{"dshgo":{"chatJsonl":{"version":1,"role":"system","hidden":false}}}}`)
	if _, err := lib.SetHidden(card, c.ID, 1, true); err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Messages []Message }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		for _, m := range request.Messages {
			if m.Content == "private" || m.Content == "internal" {
				t.Error("excluded row reached prompt")
			}
		}
		if nodes, err := lib.Tree(card, c.ID); err != nil || len(nodes) != 3 || !nodes[0].Hidden {
			t.Error(err, nodes)
		}
		if _, err := lib.SetHidden(card, c.ID, 1, false); err == nil || err.Error() != "tavern/chat-busy" {
			t.Error("mid-turn mutation", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"response"}}]}`)
	}))
	defer model.Close()
	got, err := lib.Generate(t.Context(), card, c.ID, "new", Channel{Model: "local", Endpoint: model.URL}, Channel{}, func(string) {})
	if err != nil || !slices.Equal(selectedNodes(got), []int{2, 4, 5}) {
		t.Fatal(err, got)
	}
	got, err = lib.SetHidden(card, c.ID, 1, false)
	if err != nil || !slices.Equal(selectedNodes(got), []int{1, 2, 4, 5}) {
		t.Fatal(err, got)
	}
}
