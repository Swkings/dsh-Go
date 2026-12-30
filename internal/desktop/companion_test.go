package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

func TestCompanionConnection(t *testing.T) {
	var writes atomic.Int32
	login := func() string {
		credential := rand.Text()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: credential})
				http.Redirect(w, r, "/test", http.StatusSeeOther)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/dsh-go/v1/companion":
				io.WriteString(w, `{"storeId":"same","revision":1,"state":{},"capabilities":{"memories":true}}`)
			case "/dsh-go/v1/companion/tasks":
				query := r.URL.Query()
				if r.Method != http.MethodGet || len(query) != 2 || query.Get("hostStoreId") != "tasks" || query.Get("cursor") != "page+2/=" {
					t.Error("unexpected task store, cursor or leaked connection")
				}
				io.WriteString(w, `{"v":1,"hostStoreId":"tasks","tasks":[],"nextCursor":null}`)
			case "/dsh-go/v1/companion/memories/clear":
				writes.Add(1)
				var args map[string]any
				if json.NewDecoder(r.Body).Decode(&args) != nil || len(args) != 2 || args["storeId"] != "same" || args["expectedRevision"] != 1.0 {
					t.Error("unexpected revision or leaked connection id")
				}
				io.WriteString(w, `{"storeId":"same","revision":2,"deletedCount":1}`)
			default:
				t.Error("unexpected operation")
				w.WriteHeader(404)
			}
		}))
		t.Cleanup(server.Close)
		return server.URL + "/?token=" + credential
	}
	s := New(nil)
	defer s.ServiceShutdown()
	ctx := t.Context()
	open := func() string {
		if _, err := s.Connect(ctx, login()); err != nil {
			t.Fatal(err)
		}
		value, err := s.Companion(ctx, "state", nil)
		if err != nil {
			t.Fatal(err)
		}
		return value.(map[string]any)["connection"].(string)
	}
	old, current := open(), open()
	params := map[string]any{"connection": old, "storeId": "same", "expectedRevision": 1}
	for _, op := range []string{"remember", "context", "clear", "forget", "memories", "interact", "rooms", "createRoom", "openRoom",
		"taskCapabilities", "tasks", "task", "taskFolder", "taskInput", "createTask", "cancelTask", "amendTask",
		"taskSource", "taskArtifact", "taskWorkbook", "exportTaskWorkbook"} {
		if _, err := s.Companion(ctx, op, params); !errors.Is(err, companionChanged) {
			t.Error("stale action accepted", op)
		}
	}
	if _, err := s.ExportCompanion(ctx, old, "same", 1); !errors.Is(err, companionChanged) {
		t.Error("stale export accepted")
	}
	params["connection"] = current
	if _, err := s.Companion(ctx, "clear", params); err != nil || params["connection"] != current || writes.Load() != 1 {
		t.Fatal("wrong host, replay or mutated request", err)
	}
	page, err := s.Companion(ctx, "tasks", map[string]any{"connection": current, "hostStoreId": "tasks", "cursor": "page+2/="})
	if err != nil || page.(map[string]any)["hostStoreId"] != "tasks" {
		t.Fatal("lost Host task page", err)
	}
}

func TestCompanionWidgetState(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	var refuse, hold atomic.Bool
	pending, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
			http.Redirect(w, r, "/test", http.StatusSeeOther)
			return
		case "/dsh-go/v1/companion", "/dsh-go/v1/companion/memories":
			if refuse.Load() {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if hold.Load() {
				close(pending)
				select {
				case <-release:
				case <-ctx.Done():
					return
				}
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"storeId":"private","revision":4,"asOf":900,"state":{"activity":"snack","activityUntil":3400,"thought":"private"},"widgetError":"private"}`)
		default:
			t.Error("unexpected endpoint")
		}
	}))
	defer server.Close()
	s := New(nil)
	defer s.ServiceShutdown()
	connect := func() {
		t.Helper()
		if _, err := s.Connect(ctx, server.URL+"/?token=fixture"); err != nil {
			t.Fatal(err)
		}
	}
	connect()
	var writes []mobile.WidgetState
	s.widget = func(state mobile.WidgetState) bool {
		writes = append(writes, state)
		return len(writes) == 1
	}
	for _, want := range []any{nil, "companion/widget-failed"} {
		value, err := s.Companion(ctx, "state", nil)
		doc, _ := value.(map[string]any)
		if err != nil || doc["revision"] != 4.0 || doc["widgetError"] != want {
			t.Fatal("lost Host result or accepted spoofed error", err)
		}
	}
	_, generation, _ := s.clientConnection()
	for _, operation := range []string{"state", "memories"} {
		if _, err := s.Companion(ctx, operation, map[string]any{"connection": generation, "storeId": "private"}); err != nil {
			t.Fatal(err)
		}
	}
	refuse.Store(true)
	if value, err := s.Companion(ctx, "state", nil); value != nil || err == nil || err.Error() != "companion/forbidden" {
		t.Fatal("lost Host error", err)
	}
	refuse.Store(false)

	// A reconnect to the same Host and store is a different generation.
	hold.Store(true)
	done := make(chan error, 1)
	go func() { _, err := s.Companion(ctx, "state", nil); done <- err }()
	select {
	case <-pending:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	connect()
	close(release)
	if err := <-done; !errors.Is(err, companionChanged) {
		t.Fatal("stale Host snapshot", err)
	}
	want := mobile.WidgetState{Activity: "snack", RemainingMS: 2500}
	if len(writes) != 2 || writes[0] != want || writes[1] != want {
		t.Fatal("wrong widget payload, stale publication or unrequested update")
	}
}
