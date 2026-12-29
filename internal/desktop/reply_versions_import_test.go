package desktop

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestLegacyReplyVersionsScope(t *testing.T) {
	for _, owner := range []string{"", "ssh:work", "direct:host", "cloud:work"} {
		store := new(replyStore)
		s, _ := replyFixture(t, owner, store)
		scope := s.draftTarget().key
		s.readPrefs = func(context.Context) ([]byte, error) {
			t.Fatal("opened picker for an unsupported connection")
			return nil, nil
		}
		if _, err := s.PreviewLegacyReplyVersions(t.Context(), scope); !errors.Is(err, errDisconnected) && !errors.Is(err, errDrawerUnavailable) {
			t.Fatal("unidentified host", err)
		}
		if err := s.ApplyLegacyReplyVersions(t.Context(), scope, "id"); !errors.Is(err, errDisconnected) && !errors.Is(err, errDrawerUnavailable) {
			t.Fatal("allowed unsupported confirmation", err)
		}
		if store.reads != 0 || store.writes != 0 {
			t.Fatal("touched private archive without a legacy identity")
		}
	}
	store := new(replyStore)
	s, _ := replyFixture(t, "local", store)
	scope := s.draftTarget().key
	s.readPrefs = func(context.Context) ([]byte, error) { return nil, nil }
	if preview, err := s.PreviewLegacyReplyVersions(t.Context(), scope); err != nil || preview != nil {
		t.Fatal("picker cancellation", err)
	}
	for _, raw := range []string{
		`{"flutter.reply.versions.local.local":{"forks":[]}}`,
		`{"reply.versions.computer.this":{"forks":null}}`,
		`{"reply.versions.computer.this":{"forks":[{"parentPromptSeq":1.5}]}}`,
		`<map><string name="flutter.reply.versions.computer.this">invalid</string></map>`,
	} {
		s.readPrefs = func(context.Context) ([]byte, error) { return []byte(raw), nil }
		if _, err := s.PreviewLegacyReplyVersions(t.Context(), scope); !errors.Is(err, errReplyFile) {
			t.Fatal("wrong host or malformed preferences", err)
		}
	}
	if err := s.ApplyLegacyReplyVersions(t.Context(), scope, "not-issued"); !errors.Is(err, errDrawerExpired) || store.writes != 0 {
		t.Fatal("accepted an unissued preview")
	}
}

func TestLegacyReplyVersionsCheckFailure(t *testing.T) {
	s, _ := commandHost(t, func(_ context.Context, method string, _ commandObject) commandObject {
		if method != "session/list" {
			t.Error("unexpected host operation")
		}
		return commandObject{"ok": false, "error": commandObject{"code": "gateway/forbidden", "message": "private diagnostic"}}
	})
	store := new(replyStore)
	s.drafts.store = store
	s.draftScope = newDraftScope("mobile")
	s.versions.owner = "mobile"
	scope := s.draftTarget().key
	s.readPrefs = func(context.Context) ([]byte, error) {
		return []byte(`<map><string name="flutter.reply.versions.local.local">{"forks":[{"parentSessionId":"one","parentPromptSeq":10,"childSessionId":"two"}]}</string></map>`), nil
	}
	if got, err := s.PreviewLegacyReplyVersions(t.Context(), scope); got != nil || !errors.Is(err, errReplyCheck) || store.writes != 0 {
		t.Fatal("host refusal hidden or exposed")
	}
	s.readPrefs = func(context.Context) ([]byte, error) {
		s.Disconnect()
		return []byte(`{}`), nil
	}
	if got, err := s.PreviewLegacyReplyVersions(t.Context(), scope); got != nil || !errors.Is(err, errDisconnected) {
		t.Fatal("late picker accepted")
	}
}

type unverifiedReplyStore struct {
	replyStore
}

func (m *unverifiedReplyStore) Read() ([]byte, error) {
	if m.writes != 0 {
		return nil, vault.ErrUnavailable
	}
	return m.replyStore.Read()
}

func TestLegacyReplyVersionsCommit(t *testing.T) {
	index := ReplyIndex{Forks: []ReplyFork{{"parent", 3, "child", nil, true}}, Recent: []string{"parent"}}
	plan := &legacyReplyPlan{index: index}
	store := new(replyStore)
	s, read := replyFixture(t, "local", store)
	v := s.replySession()
	commit := func() error {
		s.drafts.mu.Lock()
		defer s.drafts.mu.Unlock()
		return s.commitReplyImport(t.Context(), v, plan)
	}
	if err := commit(); !errors.Is(err, errDrawerExpired) {
		t.Fatal("applied a replaced plan")
	}
	v.preview = plan
	v.index = index
	if err := commit(); !errors.Is(err, errReplyOccupied) {
		t.Fatal("overwrote a local edit")
	}
	v.index = ReplyIndex{}
	record := draftArchive{
		Texts:     []savedDraft{{"local", DraftText{ID: "parent", Text: "text"}}},
		Workspace: map[string]string{"local": "space"},
		Replies:   map[string]ReplyIndex{"other": index},
		Folders:   map[string][]SessionFolder{"local": {{ID: "folder", Name: "keep"}}},
	}
	if err := s.drafts.write(record); err != nil {
		t.Fatal(err)
	}
	store.locked = true
	if err := commit(); !errors.Is(err, vault.ErrUnavailable) {
		t.Fatal("lost write failure")
	}
	store.locked = false
	v.preview = plan
	if err := commit(); err != nil || !reflect.DeepEqual(read(), index) {
		t.Fatal("verified commit failed", err)
	}
	record.Replies["local"] = index
	if saved, err := s.drafts.read(); err != nil || !reflect.DeepEqual(saved, record) {
		t.Fatal("lost unrelated encrypted data")
	}
	v.index = ReplyIndex{}
	v.preview = plan
	if err := commit(); !errors.Is(err, errReplyOccupied) {
		t.Fatal("replaced an existing on-disk index")
	}
	s.drafts.store = new(unverifiedReplyStore)
	v.known = map[string]bool{}
	if err := commit(); !errors.Is(err, errReplyUnconfirmed) || v.known != nil {
		t.Fatal("reported success without readback or retained stale cache", err)
	}
}
