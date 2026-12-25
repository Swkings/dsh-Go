package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSearchHostChange(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-search", Value: rand.Text()})
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		if r.URL.Path != "/api/session/search" {
			t.Error("unexpected fallback")
			w.WriteHeader(500)
			return
		}
		var req struct {
			RPCID   string `json:"rpcId"`
			Payload struct {
				Args struct{ Request struct{ Query string } }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		type object = map[string]any
		var result object
		switch req.Payload.Args.Request.Query {
		case "malformed":
			result = object{"ok": false, "error": object{"code": "gateway/internal", "message": "private query detail"}}
		case "wait":
			close(started)
			<-release
			result = object{"ok": true, "value": object{"items": []object{{"sessionId": "old", "snippet": "old host text"}}}}
		default:
			result = object{"ok": true, "value": object{"items": []object{}}}
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": req.RPCID, "result": result})
	}))
	defer srv.Close()
	defer close(release)
	s := New(nil)
	defer s.Disconnect()
	connect := func() {
		if _, err := s.Connect(t.Context(), srv.URL+"/?token="+rand.Text()); err != nil {
			t.Fatal(err)
		}
	}
	connect()
	if page, err := s.SearchSessions(t.Context(), "none"); err != nil || page.Items == nil {
		t.Fatal("missing empty list", err)
	}
	if _, err := s.SearchSessions(t.Context(), "malformed"); err == nil || err.Error() != "dsh/search-failed" {
		t.Fatal("provider diagnostics exposed")
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := s.SearchSessions(ctx, "late"); err == nil || err.Error() != "dsh/search-timeout" {
		t.Fatal("missing timeout", err)
	}
	done := make(chan error, 1)
	go func() {
		page, err := s.SearchSessions(t.Context(), "wait")
		if len(page.Items) != 0 {
			t.Error("leaked results across connections")
		}
		done <- err
	}()
	<-started
	connect()
	select {
	case err := <-done:
		if !errors.Is(err, errDisconnected) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("host replacement did not cancel search")
	}
}
