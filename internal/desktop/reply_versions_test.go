package desktop

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/vault"
)

type replyStore struct {
	memoryStore
	reads, writes int
}

func (m *replyStore) Read() ([]byte, error)   { m.reads++; return m.memoryStore.Read() }
func (m *replyStore) Write(data []byte) error { m.writes++; return m.memoryStore.Write(data) }

func replyFixture(t *testing.T, owner string, store vault.Store) (*Service, func() ReplyIndex) {
	t.Helper()
	s := New(nil)
	s.drafts.store = store
	s.replace(&dsh.Client{}, nil, owner)
	connection, _ := s.PromptConnection()
	return s, func() ReplyIndex {
		t.Helper()
		index, err := s.ReplyVersions(connection)
		if err != nil {
			t.Fatal(err)
		}
		return index
	}
}

func TestReplyVersionsPersistence(t *testing.T) {
	store := new(replyStore)
	store.data = []byte(`[{"owner":"local","id":"a","text":"legacy","setup":{"preset":"minimal"}}]`)
	s, read := replyFixture(t, "local", store)
	st := &stream{ctx: t.Context()}
	s.streams["chat"] = st
	observe := func(id string, seq *int64) {
		s.updateChatScope(st, id, "snapshot")
		s.observeReply(st, seq)
	}
	observe("unrelated", nil)
	if store.reads != 0 || store.writes != 0 {
		t.Fatal("a plain Watch touched storage")
	}
	initial := read()
	if initial.Forks == nil || initial.Recent == nil || len(initial.Forks) != 0 || initial.Unsaved {
		t.Fatal("initial state")
	}
	observe("unrelated", nil)
	read()
	if store.reads != 1 || store.writes != 0 {
		t.Fatal("an unrelated conversation touched storage after the initial load")
	}
	v := s.replySession()
	s.recordReply(v, &ReplyFork{ParentSessionID: "a", ParentPromptSeq: 10, ChildSessionID: "b", Edited: true})
	observe("b", nil)
	pending := read()
	if pending.Forks[0].ChildPromptSeq != nil {
		t.Fatal("pending fork bound too early")
	}
	seq, later := int64(14), int64(40)
	s.observeReply(st, &seq)
	writes := store.writes
	observe("b", &later)
	s.recordReply(v, &ReplyFork{ParentSessionID: "a", ParentPromptSeq: 1, ChildSessionID: "b"})
	s.recordReply(v, &ReplyFork{ParentSessionID: "b", ParentPromptSeq: 1, ChildSessionID: "a"})
	if store.writes != writes || pending.Forks[0].ChildPromptSeq != nil {
		t.Fatal("duplicate, cycle or later turn rewrote a version")
	}
	s.recordReply(v, &ReplyFork{ParentSessionID: "b", ParentPromptSeq: 40, ChildSessionID: "c"})
	observe("c", nil)
	observe("b", &seq)
	observe("a", nil)
	drafts, err := s.LoadDrafts()
	if err != nil || len(drafts.Texts) != 1 || drafts.Texts[0].Text != "legacy" || drafts.Texts[0].Setup.Preset != "minimal" {
		t.Fatal("legacy draft lost in migration")
	}
	var changes []DraftText
	for i := 0; i < 34; i++ {
		changes = append(changes, DraftText{ID: strconv.Itoa(i), Text: "draft"})
	}
	if err := s.SaveDrafts(drafts.Scope, changes); err != nil {
		t.Fatal(err)
	}
	other, otherRead := replyFixture(t, "cloud:pc", store)
	if len(otherRead().Forks) != 0 {
		t.Fatal("crossed owners")
	}
	other.recordReply(other.replySession(), &ReplyFork{ParentSessionID: "a", ParentPromptSeq: 1, ChildSessionID: "b"})
	restored, readBack := replyFixture(t, "local", store)
	got := readBack()
	if len(got.Forks) != 2 || !got.Forks[0].Edited || got.Forks[0].ChildPromptSeq == nil || *got.Forks[0].ChildPromptSeq != seq ||
		got.Forks[1].ParentSessionID != "b" || !slices.Equal(got.Recent, []string{"c", "b", "a"}) {
		t.Fatal("lost version history, inheritance or selection across owners and restart")
	}
	if drafts, err = restored.LoadDrafts(); err != nil || len(drafts.Texts) != 30 {
		t.Fatal("version metadata changed draft eviction")
	}
}

func TestReplyVersionsStorage(t *testing.T) {
	for _, tc := range []struct {
		name, owner             string
		broken, locked, unsaved bool
	}{
		{"guest", "", false, false, false}, {"locked", "local", false, true, true}, {"unreadable", "local", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := new(replyStore)
			if tc.broken {
				store.data = []byte("broken")
			}
			before := bytes.Clone(store.data)
			store.locked = tc.locked
			s, read := replyFixture(t, tc.owner, store)
			s.recordReply(s.replySession(), &ReplyFork{ParentSessionID: "a", ParentPromptSeq: 10, ChildSessionID: "b"})
			if index := read(); index.Unsaved != tc.unsaved || len(index.Forks) != 1 || !bytes.Equal(store.data, before) {
				t.Fatal("storage failure damaged the record or lost the live fork")
			}
			if tc.owner == "" && (store.reads != 0 || store.writes != 0) {
				t.Fatal("temporary host touched the vault")
			}
		})
	}
}

type delayedReplies struct {
	memoryStore
	entered, release chan struct{}
}

func (m *delayedReplies) Read() ([]byte, error) {
	select {
	case <-m.entered:
	default:
		close(m.entered)
		<-m.release
	}
	return m.memoryStore.Read()
}

func TestReplyVersionsLateRead(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s := New(nil)
	defer s.ServiceShutdown()
	storage := &delayedReplies{entered: make(chan struct{}), release: make(chan struct{})}
	s.drafts.store = storage
	reject := func(http.ResponseWriter, *http.Request) { t.Error("reading local versions called the Host") }
	old := promptHost(t, s, reject)
	before := s.replySession()
	done := make(chan error, 1)
	go func() { _, err := s.ReplyVersions(old); done <- err }()
	select {
	case <-ctx.Done():
		t.Fatal("missing vault read")
	case <-storage.entered:
	}
	current := promptHost(t, s, reject)
	close(storage.release)
	if err := <-done; !errors.Is(err, errDisconnected) {
		t.Fatal("a delayed read crossed a connection")
	}
	s.recordReply(s.replySession(), &ReplyFork{ParentSessionID: "a", ParentPromptSeq: 2, ChildSessionID: "b"})
	s.recordReply(before, &ReplyFork{ParentSessionID: "a", ParentPromptSeq: 1, ChildSessionID: "b"})
	if _, err := s.ReplyVersions(old); !errors.Is(err, errDisconnected) {
		t.Fatal("stale generation accepted")
	}
	if page, err := s.ReplyVersions(current); err != nil || len(page.Forks) != 1 || page.Forks[0].ParentPromptSeq != 2 {
		t.Fatal("late fork replaced current state")
	}
}
