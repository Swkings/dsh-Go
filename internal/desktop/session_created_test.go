package desktop

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionFoldersSort(t *testing.T) {
	store := new(replyStore)
	connect := draftConnection(t, store)
	s, drafts := connect("a")
	page, err := s.LoadSessionFolders()
	if err != nil || page.Sort != "activity" || store.writes != 0 {
		t.Fatal("legacy drawer didn't default to activity", err)
	}
	page.Sort = "created"
	if err := s.SaveSessionFolders(page); err != nil {
		t.Fatal(err)
	}
	other, _ := connect("b")
	if b, err := other.LoadSessionFolders(); err != nil || b.Sort != "activity" {
		t.Fatal("sort crossed hosts", err)
	}
	if err := s.SaveSessionFolders(SessionFolders{Scope: drafts.Scope, Folders: []SessionFolder{{ID: "a", Name: "One"}}}); err != nil {
		t.Fatal(err)
	}
	s, _ = connect("a")
	page, err = s.LoadSessionFolders()
	if err != nil || page.Sort != "created" || len(page.Folders) != 1 {
		t.Fatal("folder-only edit lost the sort", err)
	}
	page.Sort = "activity"
	if err := s.SaveSessionFolders(page); err != nil {
		t.Fatal(err)
	}
	if again, err := s.LoadSessionFolders(); err != nil || !reflect.DeepEqual(page, again) {
		t.Fatal("resetting the sort changed the folders", err)
	}
}

func TestSessionCreatedAt(t *testing.T) {
	type obj = commandObject
	var active, calls atomic.Int32
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	s, _ := commandHost(t, func(ctx context.Context, method string, args obj) obj {
		if method == "session/list" {
			return obj{"ok": true, "value": obj{"items": []obj{{"sessionId": "a", "updatedAt": 999}}}}
		}
		req := args["request"].(obj)
		address := req["address"].(obj)
		id := address["sessionId"].(string)
		if method != "session/page" || len(req) != 3 || address["kind"] != "session" || id == "" ||
			req["throughSeq"] != 0.0 || req["maxMessages"] != 1.0 {
			t.Error("expected only an addressed first-event page")
		}
		if active.Add(1) > 2 {
			t.Error("more than two concurrent reads")
		}
		defer active.Add(-1)
		if calls.Add(1) <= 2 {
			started <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
				return nil
			}
		}
		if id == "denied" {
			return obj{"ok": false, "error": obj{"code": "gateway/forbidden", "message": "private reason"}}
		}
		event := obj{"seq": 0, "time": 123, "data": obj{"text": "private message"}}
		switch id {
		case "b":
			event["time"] = 456
		case "later":
			event["seq"] = 1
		case "missing":
			delete(event, "seq")
		case "invalid":
			event["time"] = -1
		}
		return obj{"ok": true, "value": obj{"records": []obj{{"event": event}}}}
	})
	store := new(replyStore)
	s.drafts.store = store
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	connection, _ := s.PromptConnection()
	if rows, err := s.Sessions(ctx); err != nil || len(rows) != 1 || calls.Load() != 0 || store.reads != 0 {
		t.Fatal("normal session listing fetched history", err)
	}
	want := map[string]int64{"a": 123, "b": 456}
	done := make(chan error, 2)
	for range 2 {
		go func() {
			got, err := s.SessionCreatedAt(ctx, connection, []string{"", "a", "a", "b", "later", "missing", "invalid", "denied"})
			if err == nil && !maps.Equal(got, want) {
				t.Error("returned unconfirmed times or lost a successful sibling")
			}
			done <- err
		}()
	}
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("did not start both workers")
		}
	}
	target := s.draftTarget()
	if err := s.SaveDrafts(target.key, []DraftText{{ID: "a", Text: "keep"}}); err != nil {
		t.Fatal(err)
	}
	close(release)
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	record, err := s.drafts.read()
	if err != nil || len(record.Texts) != 1 || record.Texts[0].Text != "keep" || calls.Load() != 6 ||
		!maps.Equal(record.Created[target.owner], want) || bytes.Contains(store.data, []byte("private")) {
		t.Fatal("lost a draft, repeated a read, or retained sensitive or missing data", err)
	}
	if _, err := s.Connect(ctx, strings.TrimPrefix(target.owner, "direct:")+"?token=fixture"); err != nil {
		t.Fatal("reconnect failed")
	}
	next, _ := s.PromptConnection()
	if _, err := s.SessionCreatedAt(ctx, connection, []string{"a"}); !errors.Is(err, errDisconnected) {
		t.Fatal("old handle returned persisted data")
	}
	if got, err := s.SessionCreatedAt(ctx, next, []string{"a", "denied"}); err != nil ||
		!maps.Equal(got, map[string]int64{"a": 123}) || calls.Load() != 7 {
		t.Fatal("expected only the failed read to retry after reconnect", err)
	}
}

func TestSessionCreatedMemoryOnly(t *testing.T) {
	for _, owner := range []string{"temporary", "unreadable"} {
		t.Run(owner, func(t *testing.T) {
			var calls atomic.Int32
			s, _ := commandHost(t, func(context.Context, string, commandObject) commandObject {
				calls.Add(1)
				return commandObject{"ok": true, "value": commandObject{"records": []commandObject{
					{"event": commandObject{"seq": 0, "time": 321}},
				}}}
			})
			store := new(replyStore)
			s.drafts.store = store
			if owner == "temporary" {
				s.draftScope = draftScope{}
			} else {
				store.data = []byte("invalid")
			}
			conn, _ := s.PromptConnection()
			for range 2 {
				if got, err := s.SessionCreatedAt(t.Context(), conn, []string{"a"}); err != nil || got["a"] != 321 {
					t.Fatal("lost in-memory creation time", err)
				}
			}
			if calls.Load() != 1 || store.writes != 0 || owner == "temporary" && store.reads != 0 {
				t.Fatal("retried a page, touched a guest vault or overwrote an unreadable archive")
			}
		})
	}
}

func TestSessionCreatedOwner(t *testing.T) {
	for _, change := range []string{"host", "cancel"} {
		t.Run(change, func(t *testing.T) {
			started := make(chan struct{})
			s, _ := commandHost(t, func(ctx context.Context, _ string, _ commandObject) commandObject {
				close(started)
				<-ctx.Done()
				return nil
			})
			store := new(replyStore)
			s.drafts.store = store
			connection, _ := s.PromptConnection()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				got, err := s.SessionCreatedAt(ctx, connection, []string{"a"})
				if got != nil {
					t.Error("published a canceled result")
				}
				done <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("page never requested")
			}
			want := context.Canceled
			if change == "host" {
				promptHost(t, s, func(http.ResponseWriter, *http.Request) { t.Error("read reached replacement host") })
				want = errDisconnected
			} else {
				cancel()
			}
			if err := <-done; !errors.Is(err, want) || store.writes != 0 {
				t.Fatal("late reply retained", err)
			}
		})
	}
}
