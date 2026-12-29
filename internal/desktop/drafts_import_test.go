package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestLegacyDraftPreview(t *testing.T) {
	store := new(replyStore)
	s, _ := replyFixture(t, "pair:computer", store)
	scope := s.draftTarget().key
	st := &stream{ctx: t.Context()}
	s.streams["chat"] = st
	s.updateChatScope(st, "a", "snapshot")
	raw := `{"a":{"t":"正文\nsecond \ufffdPNG\u0000bytes","at":42,"extra":"ignored"},"b":1,"new":{"t":"unsent","at":51}}`
	prefs, _ := json.Marshal(map[string]string{"flutter.chat_drafts_v1": raw, "other": "unrelated"})
	s.readPrefs = func(context.Context) ([]byte, error) { return prefs, nil }
	if text, err := s.PreviewLegacyDraft(t.Context(), scope, "a"); err != nil || text != "正文\nsecond" {
		t.Fatal("wrong session or binary suffix", err)
	}
	if text, err := s.PreviewLegacyDraft(t.Context(), scope, "b"); text != "" || !errors.Is(err, errDisconnected) {
		t.Fatal("exposed another session", err)
	}
	s.updateChatScope(st, "a", "reset")
	s.readPrefs = func(context.Context) ([]byte, error) {
		return []byte(`<map><string name="chat_drafts_v1">` + raw + `</string></map>`), nil
	}
	if text, err := s.PreviewLegacyDraft(t.Context(), scope, ""); err != nil || text != "unsent" {
		t.Fatal("missing new draft", err)
	}
	if store.reads+store.writes != 0 {
		t.Fatal("preview accessed saved drafts")
	}
}

func TestLegacyDraftBoundaries(t *testing.T) {
	s, _ := replyFixture(t, "local", new(replyStore))
	scope := s.draftTarget().key
	s.readPrefs = func(context.Context) ([]byte, error) { t.Fatal("unexpected picker"); return nil, nil }
	for _, c := range [][2]string{{"stale", ""}, {scope, "new"}, {scope, "unwatched"}} {
		if text, err := s.PreviewLegacyDraft(t.Context(), c[0], c[1]); text != "" || err == nil {
			t.Fatal("accepted stale or ambiguous session")
		}
	}
	s.readPrefs = func(context.Context) ([]byte, error) { return nil, nil }
	if text, err := s.PreviewLegacyDraft(t.Context(), scope, ""); text != "" || err != nil {
		t.Fatal("cancel", err)
	}
	for row, want := range map[string]error{
		`null`: errDraftMissing, `{"t":3,"at":1}`: errDraftMissing, `{"t":"unfinished"}`: errDraftMissing,
		`{"t":"\ufffdPNG\u0000","at":0}`: errDraftMissing, `{"t":"note\npassword=example","at":1}`: errDraftSensitive,
	} {
		s.readPrefs = func(context.Context) ([]byte, error) { return []byte(`{"chat_drafts_v1":{"new":` + row + `}}`), nil }
		if text, err := s.PreviewLegacyDraft(t.Context(), scope, ""); text != "" || !errors.Is(err, want) {
			t.Fatal("unsafe or unreadable draft", err)
		}
	}
	st := &stream{ctx: t.Context()}
	s.streams["chat"] = st
	s.updateChatScope(st, "a", "snapshot")
	s.readPrefs = func(context.Context) ([]byte, error) {
		s.updateChatScope(st, "a", "snapshot")
		return []byte(`{"chat_drafts_v1":{"a":{"t":"old","at":1}}}`), nil
	}
	if text, err := s.PreviewLegacyDraft(t.Context(), scope, "a"); text != "" || !errors.Is(err, errDisconnected) {
		t.Fatal("stale picker result", err)
	}
}
