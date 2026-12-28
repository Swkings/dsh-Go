package tavern

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func eventStep(t *testing.T, l *Library, card, id, finish string, want bool) DirectorState {
	t.Helper()
	channel := directorMain(t, func(w http.ResponseWriter, messages []Message) {
		if slices.Contains(messages, Message{"system", "next {{user}}"}) != want {
			t.Error("wrong delivery", messages)
		}
		for _, token := range []string{"next 小王", "pending-event", "local notice", "island found", "private-rules", "private-pack-prompt", "eventRules", "dshgoDirectorEventRuntime"} {
			if strings.Contains(string(encoded(messages)), token) {
				t.Error("event data leaked", token)
			}
		}
		fmt.Fprintf(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":%q}]}`, finish)
	})
	if _, err := l.Generate(t.Context(), card, id, "go", channel, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	v, err := l.Director(card, id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCardEventTurnCommit(t *testing.T) {
	l, card, id := directorLibrary(t, eventCardJSON(), "")
	planCardEvent(t, l, card, id)
	if _, err := l.SetDirector(card, id, true, 100); err != nil {
		t.Fatal(err)
	}
	aborted := eventStep(t, l, card, id, "length", false)
	if aborted.Events["consumed"] != 0 || aborted.Events["pending"] != 0 {
		t.Fatal("truncated", aborted.Events)
	}
	got := eventStep(t, l, card, id, "stop", false)
	v := stateRead(t, l, card, id)
	if !stateEqual(v.Values, storyObject{"day": 3}) || got.Story["currentActId"] != "port" {
		t.Fatal("expected dawn, then named handler, then story", v.Values, got.Story)
	}
	if len(v.Effects) != 3 || v.Effects[0]["source"] != "directorEvent" || got.Events["pending"] != 1 || got.Events["consumed"] != 2 || got.Events["fired"] != 1 {
		t.Fatal(v.Effects, got.Events)
	}
	if !slices.Equal(got.Events["notices"].([]string), []string{"local notice"}) || !slices.Equal(got.Events["unlocks"].([]string), []string{"island found"}) {
		t.Fatal(got.Events)
	}
	for _, token := range []string{"next {{user}}", "pending-event", "private-rules"} {
		if strings.Contains(string(encoded(got.Events)), token) {
			t.Fatal("private event data in panel")
		}
	}
	history, err := l.Export(card, id)
	if err != nil || strings.Contains(string(history), "pending-event") || strings.Contains(string(history), "actualValue") || !strings.Contains(string(history), "next {{user}}") {
		t.Fatal("incomplete or unsafe portable event", err)
	}
	copyChat, err := l.New(card, "", string(history))
	if err != nil {
		t.Fatal(err)
	}
	copied, err := l.Director(card, copyChat.ID)
	if err != nil || copied.Events["pending"] != 1 || copied.Events["consumed"] != 2 || copied.Output != nil {
		t.Fatal("copy", err, copied)
	}
	if _, err := l.SetDirector(card, id, false, 100); err != nil {
		t.Fatal(err)
	}
	if off := eventStep(t, l, card, id, "stop", false); off.Events["pending"] != 1 {
		t.Fatal("disabled", off.Events)
	}
	if _, err := l.SetDirector(card, id, true, 100); err != nil {
		t.Fatal(err)
	}
	if partial := eventStep(t, l, card, id, "length", true); partial.Events["pending"] != 1 {
		t.Fatal("partial", partial.Events)
	}
	if confirmed := eventStep(t, l, card, id, "stop", true); confirmed.Events["pending"] != 0 {
		t.Fatal("confirmed", confirmed.Events)
	}
	eventStep(t, l, card, id, "stop", false)
	if _, err := l.Change(card, id, v.NodeID+1, "branch", "other course"); err != nil {
		t.Fatal(err)
	}
	if branch, err := l.Director(card, id); err != nil || branch.Events["pending"] != 1 {
		t.Fatal("changed earlier branch", err, branch.Events)
	}
}

func TestCardEventTurnEffectsOnly(t *testing.T) {
	for _, schema := range []bool{true, false} {
		raw := `{"name":"S","first_mes":"A","extensions":{"dshgo":{` + eventDirector + `}}}`
		if schema {
			raw = eventCardJSON()
		}
		l, card, id := directorLibrary(t, raw, "")
		if schema {
			if _, err := l.SetStateEnabled(card, id, stateRead(t, l, card, id).Revision, false); err != nil {
				t.Fatal(err)
			}
		}
		planCardEvent(t, l, card, id)
		if got := eventStep(t, l, card, id, "stop", false); got.Events["consumed"] != 0 || got.Events["pending"] != 0 {
			t.Fatal("disabled director", got.Events)
		}
		if _, err := l.SetDirector(card, id, true, 100); err != nil {
			t.Fatal(err)
		}
		got := eventStep(t, l, card, id, "stop", false)
		if got.Events["consumed"] != 1 || got.Events["pending"] != 1 || got.Events["fired"] != 1 {
			t.Fatal("effects only", got.Events)
		}
		if schema && !stateEqual(stateRead(t, l, card, id).Values, storyObject{"day": 1}) {
			t.Fatal("disabled state changed")
		}
		got = eventStep(t, l, card, id, "stop", true)
		if got.Events["pending"] != 0 || got.Events["consumed"] != 1 || len(got.Events["notices"].([]string)) != 0 {
			t.Fatal("duplicate effect", got.Events)
		}
		planCardEvent(t, l, card, id)
		got = eventStep(t, l, card, id, "stop", false)
		if got.Events["pending"] != 0 || got.Events["consumed"] != 1 {
			t.Fatal("once handler fired twice", got.Events)
		}
	}
}

func TestCardEventContinueKeepsCommittedEffects(t *testing.T) {
	const raw = `{"name":"S","first_mes":"A","extensions":{"dshgo":{"director":{"eventRules":{"v":1,"note":"metadata","rules":[{"id":"f","name":"proposal","once":true,"when":true,"do":[{"type":"notice","text":"land"}]}]}}}}}`
	l, card, id := directorLibrary(t, raw, "")
	planCardEvent(t, l, card, id)
	if _, err := l.SetDirector(card, id, true, 100); err != nil {
		t.Fatal(err)
	}
	got := eventStep(t, l, card, id, "stop", false)
	if !slices.Equal(got.Events["notices"].([]string), []string{"land"}) {
		t.Fatal(got.Events)
	}
	leaf := stateRead(t, l, card, id).NodeID
	if _, err := l.ContinueReply(t.Context(), card, id, leaf, storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	after, err := l.Director(card, id)
	if err != nil || !slices.Equal(after.Events["notices"].([]string), []string{"land"}) {
		t.Fatal("noncommitting continuation erased events", err, after.Events)
	}
}
