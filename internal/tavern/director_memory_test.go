package tavern

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func memoryLibrary(t *testing.T) (*Library, string, string) {
	t.Helper()
	source := legacyV5(t)
	fixtureSQL(t, source, `
		INSERT INTO memories VALUES
		('private-id','story','{"comment":"{{incvar::title}}","uid":"wrong","world":"wrong","key":["private-key"],
			"content":"PRIVATE_BODY={{incvar::pass}}","sticky":4,"cooldown":5}'),
		('alias','story','{"keywords":["signal"],"content":"PRIVATE_MATCH"}'),
		('constant','story','{"pinned":true,"content":"PRIVATE_PINNED"}'),
		('blocked','story','{"disable":true,"constant":true,"content":"PRIVATE_DISABLED"}'),
		('other','story','{"key":["absent"],"keywords":["signal"],"constant":false,"pinned":true,"content":"PRIVATE_OTHER"}');`)
	l, card, id, _ := migrateStory(t, source, "story")
	t.Cleanup(l.Close)
	return l, card, id
}

// Mirrors t18_director_prefetch_test.dart, with a separate per-chat opt-in.
func TestDirectorMemoryPrompt(t *testing.T) {
	l, card, id := memoryLibrary(t)
	var plans atomic.Int32
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		raw := string(encoded(in))
		if strings.Contains(raw, "PRIVATE_") || strings.Contains(raw, "private-key") || in.Previous != "" {
			t.Error("private body, keyword or stale notes in helper prompt")
		}
		if plans.Add(1) == 1 {
			if strings.Contains(raw, `"kind":"memory"`) {
				t.Error("catalog without consent")
			}
			directorSuccess(w, "before")
			return
		}
		ref := DirectorReference{Kind: "memory", ID: "private-id"}
		want := directorCatalogEntry{Reference: ref, Title: "{{incvar::title}}", BookTitle: "Memory"}
		if !slices.Contains(in.Catalog, want) || !slices.Contains(in.Catalog, directorCatalogEntry{
			Reference: DirectorReference{Kind: "memory", ID: "blocked"}, BookTitle: "Memory", Disabled: true}) {
			t.Error("incomplete or expanded catalog")
		}
		out := DirectOutput{Notes: "hidden-plan", Suggestions: []DirectorSuggestion{{Text: "a"}, {Text: "b"}, {Text: "c"}},
			Prefetch: []DirectorReference{ref, ref, {Kind: "memory", ID: "blocked"}, {Kind: "memory", ID: "missing"},
				{Kind: "worldInfo", BookID: "dshgo:memory:story", UID: "other"}}, Events: []DirectorEvent{}}
		io.WriteString(w, directMessage(directWireCall(string(encoded(out)))))
	})
	prompts := make(chan string, 1)
	main := directorMain(t, func(w http.ResponseWriter, messages []Message) {
		prompts <- string(encoded(messages))
		io.WriteString(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":"stop"}]}`)
	})
	send := func(want bool) {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "signal", main, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		text := <-prompts
		if !want && strings.Contains(text, "PRIVATE_") {
			t.Fatal("memory without grant or eligible plan")
		}
		if want && (strings.Count(text, "PRIVATE_BODY=1") != 1 || !strings.Contains(text, "PRIVATE_MATCH") ||
			!strings.Contains(text, "PRIVATE_PINNED") || strings.Contains(text, "PRIVATE_OTHER") ||
			strings.Contains(text, "PRIVATE_DISABLED") || strings.Contains(text, "hidden-plan")) {
			t.Fatal("wrong prefetch, gates or keyword activation")
		}
	}
	plan := func() {
		t.Helper()
		if s, err := l.RunDirector(t.Context(), card, id, helper); err != nil || s.Stale || s.Output == nil || s.Failure != "" {
			t.Fatal("manual planning", err)
		}
	}
	plan()
	send(false)
	if s, err := l.SetDirectorMemory(card, id, true); err != nil || !s.Stale || s.Enabled {
		t.Fatal("grant revived earlier plan", err)
	}
	send(false)
	plan()
	send(true)
	if vars := savedLocal(t, l, card, id); vars.get("title") != "" || vars.get("pass") != "1" {
		t.Fatal("wrong macro pass")
	}
	if raw, err := l.Export(card, id); err != nil || bytes.Contains(raw, []byte("private-id")) ||
		bytes.Contains(raw, []byte("PRIVATE_")) || bytes.Contains(raw, []byte("dshgo:memory:story")) {
		t.Fatal("memory or private timer identity reached JSONL", err)
	}
	for _, enabled := range []bool{false, true} {
		if s, err := l.SetDirectorMemory(card, id, enabled); err != nil || !s.Stale || s.Output != nil {
			t.Fatal("grant transition exposed old plan", err)
		}
		if s, err := l.Director(card, id); err != nil || s.Output != nil || s.UpdatedAt != 0 {
			t.Fatal("rereading exposed old notes", err)
		}
		send(false)
	}
	plan()
	if _, err := l.Change(card, id, 2, "select", ""); err != nil {
		t.Fatal(err)
	}
	send(false)
}

func TestDirectorMemoryIdentityAndExpiry(t *testing.T) {
	m := &directorMemories{BookID: "dshgo:memory:x", Enabled: true, Rows: []directorMemory{
		{ID: "9", Entry: json.RawMessage(`{"content":"private","key":["no"]}`), ExpiresAt: 101},
		{ID: "2", Entry: json.RawMessage(`{"content":"blocked","key":["no"]}`), ExpiresAt: 100},
	}}
	cat := directorCatalog(m.withBook(nil, 99), 1)
	if len(cat) != 2 || cat[0].Reference.ID != "2" || len(m.withBook(nil, 101)) != 0 {
		t.Fatal("numeric key order or expiry")
	}
	private := m.withBook(nil, 100)
	shadow := directorBook(t, m.BookID, "global", `{"entries":{"9":{"content":"foreign"}}}`)
	rebound := m.withBook([]worldBook{shadow}, 100)
	public := directorCatalog(rebound, 1)
	if len(public) != 1 || public[0].Reference.Kind != "worldInfo" {
		t.Fatal("shadow claimed memory identity")
	}
	for _, tc := range []struct {
		ref   DirectorReference
		books []worldBook
	}{
		{cat[1].Reference, rebound}, {public[0].Reference, private}, {cat[0].Reference, private},
	} {
		turn := newMacros(macroCard{}, "user")
		turn.applyDirector(&DirectOutput{Prefetch: []DirectorReference{tc.ref}}, []DirectorReference{tc.ref})
		msgs, _, err := turn.worldPrompt(t.Context(), tree{{Row: fields{}}}, Chat{}, "ask", tc.books)
		if err != nil || strings.Contains(string(encoded(msgs)), "private") || strings.Contains(string(encoded(msgs)), "foreign") {
			t.Fatal("rebound or expired reference admitted", err)
		}
	}
}

func TestDirectorMemoryLegacyTimer(t *testing.T) {
	m := &directorMemories{BookID: "dshgo:memory:story", Enabled: true, Rows: []directorMemory{
		{ID: "private-id", Entry: json.RawMessage(`{"key":["absent"],"content":"private-body","sticky":5}`)},
	}}
	books := m.withBook(nil, 0)
	hash := books[0].Entries[0].hash(m.BookID)
	in := worldInput{Settings: defaultWorldSettings(), MaxContext: 1024, tokens: estimateWorldTokens,
		expand: func(s string) string { return s }, Messages: []worldMessage{{Text: "ask"}}}
	in.Metadata.Timed = encoded(storyObject{"sticky": storyObject{m.BookID + ".private-id": storyObject{
		"hash": hash, "start": 0, "end": 2, "protected": false,
	}}})
	hit, err := in.evaluate(t.Context(), books)
	if err != nil || len(hit.hits) != 1 || bytes.Contains(hit.state.Timed, []byte("private-id")) {
		t.Fatal("did not consume the old timer privately", err)
	}
	in.Metadata = hit.state
	in.Messages = append(in.Messages, worldMessage{Text: "ask again"})
	after, err := in.evaluate(t.Context(), books)
	if err != nil || len(after.hits) != 0 {
		t.Fatal("re-keying extended the timer", err)
	}
}

func TestDirectorMemoryRevokeInFlight(t *testing.T) {
	l, card, id := memoryLibrary(t)
	if _, err := l.SetDirectorMemory(card, id, true); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	helper := directorHelper(t, func(w http.ResponseWriter, r *http.Request, _ directorInput) {
		close(entered)
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("late helper not stopped")
		}
		directorSuccess(w, "late")
	})
	job, err := l.manualDirector(t.Context(), card, id, helper)
	if err != nil {
		t.Fatal(err)
	}
	directorSignal(t, entered)
	if _, err := l.SetDirectorMemory(card, id, false); err != nil {
		t.Fatal(err)
	}
	directorSignal(t, job.done)
	if s := directorIdle(t, l, card, id); !errors.Is(job.err, context.Canceled) || s.Output != nil || s.MemoryEnabled {
		t.Fatal("late result published")
	}
}
