package tavern

import (
	"bytes"
	"net/http"
	"testing"
)

func TestDirectorStoryOverride(t *testing.T) {
	const host = `{"outline":"host-private-outline","acts":[{"id":"dock","goal":"host-private-goal","when":{"var":"host-private-rule"}}]}`
	const one = `{"outline":"pack-private-one","acts":[{"id":"sea"}]}`
	const two = `{"outline":"pack-private-two","acts":[{"id":"sea"}]}`
	l, card, id := directorLibrary(t, `{"name":"Guide","first_mes":"Hello","extensions":{"dshgo":{"story":`+host+`}}}`, "")
	plan := func(raw string) {
		t.Helper()
		want := parseStory(storyJSON([]byte(raw)), 1)
		helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
			if in.Previous != "" {
				t.Error("notes from a different story survived")
			}
			if raw == host {
				if !stateEqual(storyJSON(in.Card["story"]), storyJSON([]byte(host))) {
					t.Error("ordinary host story changed")
				}
			} else if in.Card["story"] != nil || bytes.Contains(encoded(in), []byte("private-")) {
				t.Error("replaced story declaration reached director")
			}
			if want == nil {
				if in.Story != nil {
					t.Error("cancelled story still has progress")
				}
			} else if in.Story["currentActId"] != want.acts[0].id || in.Story["fingerprint"] != want.fingerprint {
				t.Error("director progress does not match the effective story")
			}
			directorSuccess(w, "plan")
		})
		s, err := l.RunDirector(t.Context(), card, id, helper)
		if err != nil || s.Output == nil || s.Stale {
			t.Fatal("fresh plan failed eligibility check", err)
		}
	}
	plan(host)
	target := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	first := turnStoryPack(t, l, "voyage", "one", `{"story":`+one+`}`)
	binding := addBound(t, l, target, first)
	plan(one)
	// The visible chapter is identical. The fingerprint still changes.
	turnStoryPack(t, l, "voyage", "two", `{"story":`+two+`}`)
	editBound(t, l, target, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "two"})
	plan(two)
	turnStoryPack(t, l, "voyage", "cancel", `{"story":null}`)
	editBound(t, l, target, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "cancel"})
	plan("null")
	editBound(t, l, target, PackEdit{Kind: "remove", BindingID: binding})
	plan(host)
}
