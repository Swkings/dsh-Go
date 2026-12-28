package tavern

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func directorMain(t *testing.T, reply func(http.ResponseWriter, []Message)) Channel {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages []Message
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "main" || r.Header.Get("Authorization") != "Bearer main-test-key" {
			t.Error("main channel mismatch")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		reply(w, req.Messages)
	}))
	t.Cleanup(srv.Close)
	return Channel{Endpoint: srv.URL, Model: "main", Key: "main-test-key"}
}

func directorSignal(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("director did not reach expected state")
	}
}

// Wait for the jobs accepted by the just-committed main turn, without polling
// or relying on the speed of filesystem writes and the test HTTP handler.
func directorIdle(t *testing.T, l *Library, card, id string) DirectorState {
	t.Helper()
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	l.mu.Lock()
	queue := l.directors[path]
	l.mu.Unlock()
	if len(queue) > 0 {
		directorSignal(t, queue[len(queue)-1].done)
	}
	state, err := l.Director(card, id)
	if err != nil || state.Running {
		t.Fatal("director not idle", err)
	}
	return state
}

func TestDirectorManualBeatInMainPrompt(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, _ directorInput) { directorSuccess(w, "manual") })
	if _, err := l.RunDirector(t.Context(), card, id, helper); err != nil {
		t.Fatal(err)
	}
	var turns atomic.Int32
	main := directorMain(t, func(w http.ResponseWriter, messages []Message) {
		raw := string(encoded(messages))
		if strings.Contains(raw, "private notes") || strings.Contains(raw, "suggestion-risk") || strings.Contains(raw, "pending-event") || strings.Contains(raw, "小王决定") {
			t.Error("private or filtered output reached main")
		}
		if turns.Add(1) == 1 {
			if len(messages) < 2 || messages[len(messages)-2] != (Message{"system", "manual {{user}} beat"}) ||
				messages[len(messages)-1] != (Message{"user", "send"}) || strings.Count(raw, "manual") != 1 {
				t.Error("missing or expanded manual beat")
			}
		} else if strings.Contains(raw, "manual") {
			t.Error("stale beat entered another branch")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":"stop"}]}`)
	})
	send := func() {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "send", main, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	send()
	if state := directorIdle(t, l, card, id); state.Stale || state.Enabled || state.Failure != "" {
		t.Fatal("descendant invalidated manual plan or scheduled automatic work")
	}
	if _, err := l.Change(card, id, 1, "branch", "other"); err != nil {
		t.Fatal(err)
	}
	send()
	if state := directorIdle(t, l, card, id); !state.Stale || state.Failure != "" || turns.Load() != 2 {
		t.Fatal("branch switch failed to invalidate beat")
	}
	raw, err := l.Export(card, id)
	if err != nil || strings.Contains(string(raw), "manual") {
		t.Fatal("prompt-only beat entered the exported messages", err)
	}
}

func TestDirectorAutomaticCadence(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	if _, err := l.SetDirector(card, id, true, 2); err != nil {
		t.Fatal(err)
	}
	var helpers atomic.Int32
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		switch helpers.Add(1) {
		case 1:
			if len(in.Recent) == 0 || in.Recent[len(in.Recent)-1].Text != "answer continued" {
				t.Error("continued node not captured after commit")
			}
			directorSuccess(w, "one")
		case 2:
			if in.Previous != "one private notes" {
				t.Error("eligible notes not passed to next scheduled planner")
			}
			directorSuccess(w, "two")
		default:
			t.Error("unexpected automatic invocation")
		}
	})
	var turns atomic.Int32
	main := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		switch turns.Add(1) {
		case 1:
			w.WriteHeader(http.StatusBadGateway)
		case 2:
			io.WriteString(w, `{"choices":[{"message":{"content":"partial"},"finish_reason":"length"}]}`)
		case 3:
			io.WriteString(w, `{"choices":[{"message":{"content":"unmarked"}}]}`)
		case 4:
			io.WriteString(w, `{"choices":[{"message":{"content":"answer"},"finish_reason":"stop"}]}`)
		case 5:
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"continued"},"finish_reason":"tool_calls"}]}`+"\n\ndata: {\"choices\":[],\"usage\":{}}\n\ndata: [DONE]\n\n")
		default:
			io.WriteString(w, `{"choices":[{"message":{"content":"next"},"finish_reason":"stop"}]}`)
		}
	})
	emit := func(string) {}
	send := func() (Chat, error) { return l.Generate(t.Context(), card, id, "ask", main, helper, emit) }
	if _, err := send(); err == nil {
		t.Fatal("failed main accepted")
	}
	var chat Chat
	for range 3 {
		var err error
		chat, err = send()
		if err != nil {
			t.Fatal(err)
		}
		if got := directorIdle(t, l, card, id); got.Output != nil || got.Failure != "" || helpers.Load() != 0 {
			t.Fatal("failed/truncated main counted towards cadence")
		}
	}
	target := chat.Branches[len(chat.Branches)-1].Node
	l = &Library{dir: l.dir}
	defer l.Close()
	if _, err := l.ContinueReply(t.Context(), card, id, target, main, helper, emit); err != nil {
		t.Fatal(err)
	}
	if got := directorIdle(t, l, card, id); !got.Enabled || got.Every != 2 || got.Output == nil || got.Output.Notes != "one private notes" || helpers.Load() != 1 {
		t.Fatal("continuation did not honor persisted cadence")
	}
	if _, err := l.SendOnly(card, id, "draft"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Narrate(card, id, "wind", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Impersonate(t.Context(), card, id, main, emit); err != nil {
		t.Fatal(err)
	}
	chat, err := send()
	if err != nil {
		t.Fatal(err)
	}
	if got := directorIdle(t, l, card, id); got.Failure != "" || helpers.Load() != 1 {
		t.Fatal("manual or draft operation advanced cadence")
	}
	target = chat.Branches[len(chat.Branches)-1].Node
	if _, err := l.Regenerate(t.Context(), card, id, target, main, helper, emit); err != nil {
		t.Fatal(err)
	}
	if got := directorIdle(t, l, card, id); got.Stale || got.Output == nil || got.Output.Notes != "two private notes" || helpers.Load() != 2 {
		t.Fatal("regenerate did not trigger scheduled helper")
	}
	runs, err := l.AgentRuns(card, id)
	counts := map[string]int{}
	for _, run := range runs {
		counts[run.Kind]++
	}
	if err != nil || counts["director.tick"] != 4 || counts["director.success"] != 2 {
		t.Fatal("director history does not match completed turns and plans", err)
	}
}

func TestDirectorAutomaticStopQueue(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	if _, err := l.SetDirector(card, id, true, 1); err != nil {
		t.Fatal(err)
	}
	entered, stopped := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	helper := directorHelper(t, func(w http.ResponseWriter, r *http.Request, _ directorInput) {
		if calls.Add(1) != 1 {
			t.Error("cancelled queue sent a later helper")
			return
		}
		close(entered)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(5 * time.Second):
			t.Error("helper HTTP request not cancelled")
		}
		directorSuccess(w, "too-late")
	})
	main := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		io.WriteString(w, `{"choices":[{"message":{"content":"committed"},"finish_reason":"stop"}]}`)
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	send := func(ctx context.Context) {
		t.Helper()
		if _, err := l.Generate(ctx, card, id, "ask", main, helper, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	send(ctx)
	cancel()
	directorSignal(t, entered)
	send(t.Context())
	if state, err := l.Director(card, id); err != nil || !state.Running {
		t.Fatal("main return cancelled independent helper", err)
	}
	state, err := l.SetDirector(card, id, false, 1)
	if err != nil || state.Running || state.Enabled {
		t.Fatal("disable did not stop queue", err)
	}
	directorSignal(t, stopped)
	send(t.Context())
	if got := directorIdle(t, l, card, id); got.Output != nil || got.Failure != "" || calls.Load() != 1 {
		t.Fatal("disabled queue published a late result")
	}
	if chat, err := l.Open(card, id); err != nil || len(chat.Messages) != 7 || chat.Messages[6].Content != "committed" {
		t.Fatal("stopping lost main writes", err)
	}
}

func TestDirectorManualCancellation(t *testing.T) {
	for _, action := range []string{"cancel", "delete", "close"} {
		t.Run(action, func(t *testing.T) {
			l, card, id := directorLibrary(t, directorCardJSON, "")
			path, _ := l.path(card, id)
			entered, stopped := make(chan struct{}), make(chan struct{})
			helper := directorHelper(t, func(w http.ResponseWriter, r *http.Request, _ directorInput) {
				close(entered)
				select {
				case <-r.Context().Done():
					close(stopped)
				case <-time.After(5 * time.Second):
					t.Error("helper did not stop")
				}
				directorSuccess(w, "too-late")
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan struct{})
			var runErr error
			go func() { defer close(done); _, runErr = l.RunDirector(ctx, card, id, helper) }()
			directorSignal(t, entered)
			switch action {
			case "cancel":
				cancel()
			case "delete":
				if err := l.DeleteChat(card, id); err != nil {
					t.Fatal(err)
				}
			case "close":
				l.Close()
			}
			directorSignal(t, stopped)
			directorSignal(t, done)
			if !errors.Is(runErr, context.Canceled) {
				t.Fatal("cancel not reported", runErr)
			}
			if action == "cancel" {
				directorIdle(t, l, card, id)
			}
			if _, err := os.Stat(path + ".director"); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("late write after cancellation")
			}
		})
	}
}

func TestDirectorAutomaticFIFO(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	book, err := l.ImportBook([]byte(`{"name":"Atlas","entries":{"7":{"uid":7,"comment":"Town","content":"not sent"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := l.UseBook(card, id, book, true); err != nil {
		t.Fatal(err)
	}
	if _, err := l.SetDirector(card, id, true, 1); err != nil {
		t.Fatal(err)
	}
	main := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		io.WriteString(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":"stop"}]}`)
	})
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	helper := directorHelper(t, func(w http.ResponseWriter, r *http.Request, in directorInput) {
		n := int(calls.Add(1))
		if n > 3 {
			t.Error("hidden queued source reached planner")
			return
		}
		if len(in.Recent) != 1+2*n || in.Recent[2*n-1].Text != []string{"A", "B", "C"}[n-1] ||
			in.Previous != []string{"", "A private notes", "B private notes"}[n-1] {
			t.Error("queued source or previous notes out of order")
		}
		if n == 1 {
			if len(in.Catalog) != 1 || in.Catalog[0].BookTitle != "Atlas" || in.Catalog[0].Reference.BookID != book {
				t.Error("first helper missing current catalog")
			}
		} else if len(in.Catalog) != 0 || strings.Contains(string(encoded(in)), "Atlas") {
			t.Error("unbound book leaked to queued helper")
		}
		switch n {
		case 1:
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Second):
				t.Error("subsequent main blocked by planner")
				return
			}
			directorSuccess(w, "A")
		case 2:
			directorSuccess(w, "B")
		case 3:
			http.Error(w, "private response", http.StatusBadGateway)
		}
	})
	for _, text := range []string{"A", "B", "C", "D"} {
		chat, err := l.Generate(t.Context(), card, id, text, main, helper, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		if text == "A" {
			directorSignal(t, entered)
		}
		if text == "D" {
			// This capture became obsolete while its predecessors were still queued.
			if _, err = l.SetHidden(card, id, chat.Branches[len(chat.Branches)-1].Node, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	// B was enqueued with Atlas still bound. It must use the catalog at dispatch.
	if err := l.UseBook(card, id, book, false); err != nil {
		t.Fatal(err)
	}
	close(release)
	state := directorIdle(t, l, card, id)
	if calls.Load() != 3 || state.Failure != "tavern/model-http-502" || state.Stale || state.Output == nil || state.Output.Notes != "B private notes" {
		t.Fatal("stale queue published or helper failure replaced previous success")
	}
	chat, err := l.Open(card, id)
	if err != nil || len(chat.Messages) != 8 || chat.Messages[7].Content != "D" {
		t.Fatal("planner overwrote newer main writes", err)
	}
}
