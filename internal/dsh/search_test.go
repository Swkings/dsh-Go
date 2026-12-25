package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func searchResult(w http.ResponseWriter, id string, value object) {
	json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true, "value": value}})
}
func searchFailure(w http.ResponseWriter, id, message string) {
	json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": false, "error": object{"code": "gateway/internal", "message": message}}})
}

func TestSearchIndex(t *testing.T) {
	var lists, calls atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, args := readCall(t, r)
		switch r.URL.Path {
		case "/api/session/search":
			calls.Add(1)
			query := str(obj(args["request"])["query"])
			if query == "internal" {
				searchFailure(w, id, "session search failed: SESSION_QUERY_INDEX_FAILED")
				return
			}
			if query != "" && len(obj(args["request"])) != 1 {
				t.Error("unexpected search parameters")
			}
			if query == "disabled" {
				searchFailure(w, id, "session search is disabled")
				return
			}
			searchResult(w, id, object{"items": []object{{"sessionId": "host", "snippet": "ranked"}}, "hasMore": query == "满"})
		case "/api/session/list":
			lists.Add(1)
			rows := []object{}
			for _, key := range []string{"host", "supplement", "blank", "subagent", "side"} {
				outline := []object{{"prompt": "启动后测试𠀀5"}}
				rows = append(rows, object{"sessionId": key, "origin": key, "blank": key == "blank", "projections": object{"values": object{"turnOutline": outline}}})
			}
			searchResult(w, id, object{"items": rows})
		default:
			t.Error("redundant read")
		}
	})
	for _, query := range []string{"", "  ", strings.Repeat("🈚", 251)} {
		page, err := c.SearchSessions(t.Context(), query)
		if err != nil || page.Items == nil || len(page.Items) > 0 || calls.Load() > 0 {
			t.Fatal("invalid query sent")
		}
	}
	for _, query := range []string{"term", "かな", "한글", "满"} {
		page, err := c.SearchSessions(t.Context(), query)
		if err != nil || page.HasMore != (query == "满") || len(page.Items) != 1 || lists.Load() != 0 || page.Partial {
			t.Fatal("unexpected fallback", err)
		}
	}
	if _, err := c.SearchSessions(t.Context(), "internal"); err == nil || lists.Load() != 0 {
		t.Fatal("unexpected fallback after transient failure")
	}
	for _, query := range []string{"测试", "𠀀5"} {
		page, err := c.SearchSessions(t.Context(), query)
		if err != nil || page.Partial || page.HasMore || len(page.Items) != 2 || page.Items[0].Snippet != "ranked" || page.Items[1].SessionID != "supplement" {
			t.Fatal("wrong supplement", err)
		}
	}
	if lists.Load() != 1 {
		t.Fatal("did not reuse list projections")
	}
	if _, err := c.SearchSessions(t.Context(), "disabled"); err != nil {
		t.Fatal(err)
	}
	n := calls.Load()
	page, err := c.SearchSessions(t.Context(), "测试")
	if err != nil || !page.Partial || len(page.Items) != 2 || calls.Load() != n || lists.Load() != 1 {
		t.Fatal("disabled index not remembered", err)
	}
}

func TestSearchRanking(t *testing.T) {
	rows := []searchRow{
		{id: "assistant", replies: []string{"abc shell"}},
		{id: "combined", users: []string{"ＡＢＣ", "shell"}},
		{id: "single", users: []string{"abc shell"}},
		{id: "repeated", users: []string{"ABC  shell\nshell!"}},
		{id: "mixed", users: []string{"abc"}, replies: []string{"shell"}},
	}
	page := SearchPage{}
	if err := page.supplement(t.Context(), "abc ＳＨＥＬＬ", rows); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, hit := range page.Items {
		ids = append(ids, hit.SessionID)
	}
	if !slices.Equal(ids, []string{"repeated", "single", "combined", "assistant", "mixed"}) || page.Items[0].Snippet != "ABC shell shell!" {
		t.Fatal(ids)
	}
	row := searchSnapshot(Session{SessionID: "id"}, object{
		"inbox": object{"next-turn": []any{
			object{"source": object{"kind": "schedule"}, "content": []any{object{"type": "text", "text": "ignored"}}},
			object{"source": object{"kind": "user-rpc"}, "content": []any{object{"type": "file", "text": "ignored"}, object{"type": "text", "text": "word"}}},
		}},
		"turnOutline": []any{object{"prompt": "word", "response": "word"}},
	})
	if !slices.Equal(row.users, []string{"word"}) || !slices.Equal(row.replies, []string{"word"}) {
		t.Fatal("unexpected corpus")
	}
	page = SearchPage{}
	if err := page.supplement(t.Context(), "word word", []searchRow{row}); err != nil || len(page.Items) != 1 {
		t.Fatal("repeated terms across roles")
	}
	for _, n := range []int{0, 41, 243, 494} {
		text := strings.Repeat("🧪", n) + "𐐀关键字" + strings.Repeat("🧪", 500-n)
		snippet := searchSnippet(text, map[string]int{"𐐨关键字": 1})
		if !utf8.ValidString(snippet) || strings.ContainsRune(snippet, '�') || !strings.Contains(snippet, "𐐀关键字") || searchLength(snippet) > 240 {
			t.Fatal("broken UTF-16 excerpt")
		}
	}
}

func TestSearchProjectionBudget(t *testing.T) {
	var calls, active atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, args := readCall(t, r)
		switch r.URL.Path {
		case "/api/session/search":
			searchFailure(w, id, "session search is unavailable")
		case "/api/session/list":
			rows := []object{}
			for i := 1; i <= 35; i++ {
				rows = append(rows, object{"sessionId": fmt.Sprintf("s%02d", i), "updatedAt": i})
			}
			searchResult(w, id, object{"items": rows})
		case "/api/session/projections":
			if active.Add(1) > 4 {
				t.Error("too many workers")
			}
			defer active.Add(-1)
			calls.Add(1)
			key := str(obj(args["request"])["sessionId"])
			searchResult(w, id, object{"values": object{"turnOutline": []object{{"prompt": "pending " + key}}}})
		default:
			t.Error("unexpected search method")
		}
	})
	if _, err := c.Sessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err := c.SearchSessions(t.Context(), "pending")
	if err != nil || calls.Load() != 30 || len(page.Items) != 20 || page.Items[0].SessionID != "s35" || !page.HasMore || !page.Partial {
		t.Fatal("wrong request budget", err, calls.Load())
	}
	if _, err = c.Sessions(t.Context()); err != nil {
		t.Fatal(err)
	}
	page, err = c.SearchSessions(t.Context(), "s01")
	if err != nil || calls.Load() != 35 || len(page.Items) != 1 || page.Items[0].SessionID != "s01" {
		t.Fatal("cache miss", err)
	}
}

func TestSearchCancel(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, _ := readCall(t, r)
		if r.URL.Path != "/api/session/search" {
			t.Error("new requests after cancellation")
			return
		}
		close(started)
		<-release
		searchResult(w, id, object{"items": []object{{"sessionId": "old", "snippet": "stale"}}})
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.SearchSessions(ctx, "搜索")
		done <- err
	}()
	<-started
	cancel()
	defer close(release)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("search ignored context cancellation")
	}
}
