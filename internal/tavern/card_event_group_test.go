package tavern

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestCardEventGroupEmptySource(t *testing.T) {
	for _, text := range []string{"", "first line"} {
		l, host, _ := directorLibrary(t, eventCardJSON(), "")
		actor, err := l.Import([]byte(`{"name":"Sailor","first_mes":"Welcome"}`))
		if err != nil {
			t.Fatal(err)
		}
		g := Group{Title: "Crew", Activation: "manual", MaxSpeakersPerTurn: 1, Members: []GroupMember{{CharacterID: actor.ID, ModelRole: "main"}}}
		chat, err := l.NewGroup(host, "Guest", g, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := l.SetDirector(host, chat.ID, true, 100); err != nil {
			t.Fatal(err)
		}
		planCardEvent(t, l, host, chat.ID)
		model := directorMain(t, func(w http.ResponseWriter, messages []Message) {
			if strings.Contains(string(encoded(messages)), "plan {{user}} beat") != (text == "") {
				t.Error("beat on wrong parent")
			}
			fmt.Fprint(w, `{"choices":[{"message":{"content":"hello"},"finish_reason":"stop"}]}`)
		})
		if _, err := l.GroupSend(t.Context(), host, chat.ID, text, actor.ID, model, Channel{}, func(GroupProgress) {}); err != nil {
			t.Fatal(err)
		}
		after, err := l.Director(host, chat.ID)
		if err != nil {
			t.Fatal(err)
		}
		want := 0
		if text == "" {
			want = 2
		}
		if after.Events["consumed"] != want {
			t.Errorf("input %q, consumed %v, want %d", text, after.Events["consumed"], want)
		}
	}
}
