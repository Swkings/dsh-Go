package tavern

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

func searchChat(t *testing.T, history string) (*Library, string, Chat) {
	t.Helper()
	lib := &Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(sheet))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "", history)
	if err != nil {
		t.Fatal(err)
	}
	return lib, card.ID, chat
}

func TestSearchDeepBranch(t *testing.T) {
	lib, card, chat := searchChat(t, `{"user_name":"Traveler","note":"needle"}
{"name":"Bird","mes":"West","swipes":["West","East"]}
{"name":"hidden","mes":"needle","is_system":true}
{"name":"Traveler","mes":"Continue","is_user":true}
{"name":"Bird","mes":"needle one","swipes":["needle one","needle two","needle two"],"swipe_id":0}
{"name":"Traveler","mes":"Following","is_user":true}
`)
	selectNode := func(target int) Chat {
		t.Helper()
		next, err := lib.Change(card, chat.ID, target, "select", "")
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	choices := chat.Branches[2].Choices
	// Hide the target behind both a different reply and a different root.
	selectNode(choices[1].Node)
	east := selectNode(chat.Branches[0].Choices[1].Node)
	if len(east.Messages) != 1 || east.Messages[0].Content != "East" {
		t.Fatal("expected a separate root branch")
	}
	path, err := lib.path(card, chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path + ".tree")
	if err != nil {
		t.Fatal(err)
	}
	hits, err := lib.Search(card, chat.ID, "NEEDLE")
	want := []SearchHit{
		{choices[2].Node, "Bird", "needle two"},
		{choices[1].Node, "Bird", "needle two"},
		{choices[0].Node, "Bird", "needle one"},
	}
	if err != nil || !slices.Equal(hits, want) {
		t.Fatalf("unexpected candidate order or hidden matches: %v, %v", hits, err)
	}
	if after, err := os.ReadFile(path + ".tree"); err != nil || !bytes.Equal(before, after) {
		t.Fatal("search changed the selected path or saved data")
	}
	next := selectNode(hits[2].Node)
	if !slices.Equal(next.Messages, chat.Messages) || next.Branches[2].Node != hits[2].Node {
		t.Fatal("select did not restore the ancestors, exact match and continuation")
	}
	reopened := Library{dir: lib.dir}
	saved, err := reopened.Open(card, chat.ID)
	if err != nil || !slices.Equal(saved.Messages, chat.Messages) {
		t.Fatal("lost branch selection after reopen", err)
	}
}

func TestSearchLiteral(t *testing.T) {
	lib, card, chat := searchChat(t, `{"user_name":"Traveler"}
{"name":"声🐋\u0000Alias","mes":"\uFEFF海🌊 Alpha   Beta 100%_done !marker path\\x a\"b Ä\u0000Suffix {{user}}"}
{"name":"Bird","mes":"other"}
`)
	want := SearchHit{chat.Branches[0].Node, "声🐋\x00Alias", "\ufeff海🌊 Alpha   Beta 100%_done !marker path\\x a\"b Ä\x00Suffix {{user}}"}
	for _, query := range []string{"海🌊", "\ufeff海", "声🐋", "ALPHA   beta", "%", "_", "!", "path\\x", "a\"b", "Ä", "ALIAS", "🐋\x00a", "\x00suFFix", "{{user}}"} {
		hits, err := lib.Search(card, chat.ID, query)
		if err != nil || !slices.Equal(hits, []SearchHit{want}) {
			t.Errorf("query %q: %v, %v", query, hits, err)
		}
	}
	for _, query := range []string{"", " \t\n", "\ufeff", "alpha OR beta", "\" OR (", "alpha beta", "ä", "Ä\x00missing", "Traveler"} {
		hits, err := lib.Search(card, chat.ID, query)
		if err != nil || hits == nil || len(hits) != 0 {
			t.Errorf("unexpected matches for %q: %v, %v", query, hits, err)
		}
	}
	if _, err := lib.Search(card, "MISSING", ""); !os.IsNotExist(err) {
		t.Fatal("missing chat treated as empty", err)
	}
}

func TestSearchLimitAndScope(t *testing.T) {
	lib, card, chat := searchChat(t, "{}\n"+strings.Repeat("{\"name\":\"Guest\",\"mes\":\"match\"}\n", 62))
	other, err := lib.New(card, "", "{}\n{\"mes\":\"another\"}\n")
	if err != nil {
		t.Fatal(err)
	}
	hits, err := lib.Search(card, chat.ID, "match")
	if err != nil || len(hits) != 50 {
		t.Fatal("expected 50 matches", len(hits), err)
	}
	for i, hit := range hits {
		if hit.Node != 62-i {
			t.Fatal("limit applied before descending node order")
		}
	}
	if hits, err := lib.Search(card, other.ID, "match"); err != nil || len(hits) != 0 {
		t.Fatal("crossed conversation boundary", err)
	}
	otherCard, err := lib.Import([]byte(`{"name":"Other"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Search(otherCard.ID, chat.ID, "match"); !os.IsNotExist(err) {
		t.Fatal("crossed character boundary", err)
	}
}
