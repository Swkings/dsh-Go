package tavern

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

const promptPackEvents = `{"director":{"eventRules":{"v":1,"rules":[
	{"id":"private-mixed","name":"bell","when":true,"do":[
		{"type":"notice","text":"private-notice"},{"type":"prompt","text":"next {{user}}"}]},
	{"id":"private-local","name":"bell","when":true,"do":[{"type":"notice","text":"local"}]}
]}}}`

func allowPackPrompts(t *testing.T, l *Library, card, chat string) DirectorState {
	t.Helper()
	s, err := l.Director(card, chat)
	if err != nil || !s.PackPromptsAvailable || s.PackPromptsRegistry == "" {
		t.Fatal("missing prompt declaration", err)
	}
	next, err := l.SetDirectorPackPrompts(card, chat, true, s.PackPromptsRegistry)
	if err != nil || !next.PackPromptsEnabled || next.PackPromptsRegistry != s.PackPromptsRegistry || next.Enabled != s.Enabled {
		t.Fatal("unexpected prompt permission", err)
	}
	return next
}

func TestPackEventPromptGrant(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	if _, err := l.SetDirectorPackPrompts(card, chat, true, ""); !errors.Is(err, errPackPromptsUnavailable) {
		t.Fatal("granted without a declaration", err)
	}
	v1 := turnStoryPack(t, l, "bells", "1", promptPackEvents)
	v2 := turnStoryPack(t, l, "bells", "2", strings.ReplaceAll(promptPackEvents, "next", "other"))
	scope := PackTarget{Kind: "character", CardID: card}
	id := addBound(t, l, scope, v1)
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	s, err := l.Director(card, chat)
	if err != nil || !s.PackPromptsAvailable || s.PackPromptsEnabled || s.Events["handlers"] != 1 ||
		bytes.Contains(encoded(s), []byte("private-")) || bytes.Contains(encoded(s), []byte("{{user}}")) {
		t.Fatal("implicit grant or raw declaration in panel", err)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	after := eventStep(t, l, card, chat, "stop", false)
	if after.Events["consumed"] != 1 || after.Events["pending"] != 0 || len(after.Events["notices"].([]string)) != 1 {
		t.Fatal("mixed handler ran without consent")
	}
	editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: id, PackVersion: v2.Ref.PackVersion})
	if _, err := l.SetDirectorPackPrompts(card, chat, true, s.PackPromptsRegistry); !errors.Is(err, errPackPromptsStale) {
		t.Fatal("stale review", err)
	}
	enabled := allowPackPrompts(t, l, card, chat)
	if enabled.Events["handlers"] != 2 || !enabled.Stale {
		t.Fatal("stale plan acquired prompt access")
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	reopened := &Library{dir: l.dir}
	t.Cleanup(reopened.Close)
	if again := allowPackPrompts(t, reopened, card, chat); again.Stale {
		t.Fatal("unchanged permission invalidated a plan")
	}
	raw, err := l.Export(card, chat)
	if err != nil || bytes.Contains(raw, []byte(enabled.PackPromptsRegistry)) || bytes.Contains(raw, []byte("PackPromptGrant")) {
		t.Fatal("portable export contained a grant", err)
	}
	disabled, err := l.SetDirectorPackPrompts(card, chat, false, "")
	if err != nil || !disabled.Stale || disabled.PackPromptsEnabled || !disabled.Enabled {
		t.Fatal("revoke kept a plan or disabled local events", err)
	}
	if !allowPackPrompts(t, l, card, chat).Stale {
		t.Fatal("regrant revived an old plan")
	}
	editBound(t, l, scope, PackEdit{Kind: "resetOnce", BindingID: id})
	reset, err := l.Director(card, chat)
	if err != nil || reset.PackPromptsEnabled || !reset.PackPromptsAvailable || reset.PackPromptsRegistry == enabled.PackPromptsRegistry {
		t.Fatal("grant crossed a new execution epoch", err)
	}
}
