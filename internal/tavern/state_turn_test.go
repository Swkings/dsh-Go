package tavern

import (
	"context"
	"errors"
	"testing"
)

const stateTurnCard = `{"name":"Boat","first_mes":"At anchor","extensions":{"dshgo":{"v":1,
"state":{"schema":{"type":"object","properties":{"day":{"type":"integer","default":1}}},
"rules":[{"id":"dawn","when":true,"do":[{"type":"state","ops":[{"op":"add","path":"/day","value":1,"why":"dawn"}]}]}]},
"story":{"acts":[{"id":"sea","when":{">=":[{"var":"day"},3]}},{"id":"port"}]}}}}`

func TestStateFinishedTurns(t *testing.T) {
	l, card, id := directorLibrary(t, stateTurnCard, "")
	check := func(day int) StateSnapshot {
		t.Helper()
		v := stateRead(t, l, card, id)
		if !stateEqual(v.Values.(storyObject)["day"], day) {
			t.Fatal("day", day, v)
		}
		return v
	}
	send := func(finish string) {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "hello", storyModel(t, finish), Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	v := check(1)
	if len(v.Changes) != 0 {
		t.Fatal("greeting fired rules")
	}
	off, err := l.SetStateEnabled(card, id, v.Revision, false)
	if err != nil || off.AutomaticEnabled {
		t.Fatal(off, err)
	}
	if _, err = l.SetStateEnabled(card, id, v.Revision, true); !errors.Is(err, errStateStale) {
		t.Fatal(err)
	}
	send("stop")
	if check(1).AutomaticEnabled {
		t.Fatal("toggle lost")
	}
	v = check(1)
	if _, err = l.SetStateEnabled(card, id, v.Revision, true); err != nil {
		t.Fatal(err)
	}
	send("length")
	check(1)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = l.Generate(ctx, card, id, "cancel", storyModel(t, "stop"), Channel{}, func(string) {}); err == nil {
		t.Fatal("expected cancellation")
	}
	check(1)
	send("stop")
	if v = check(2); len(v.Changes) != 1 || v.Changes[0]["actor"] != "rules" {
		t.Fatal(v.Changes)
	}
	if _, err = l.SetDirector(card, id, true, 10); err != nil {
		t.Fatal(err)
	}
	send("stop")
	check(3)
	story, err := l.Director(card, id)
	if err != nil || story.Story["currentActId"] != "port" {
		t.Fatal("chapter observed pre-settlement state", story, err)
	}
}

func TestStateGroupUsesHostDefinition(t *testing.T) {
	l, host, _ := directorLibrary(t, stateTurnCard, "")
	actor, err := l.Import([]byte(counterCard))
	if err != nil {
		t.Fatal(err)
	}
	group := Group{Title: "Crew", Activation: "manual", MaxSpeakersPerTurn: 1, Members: []GroupMember{{CharacterID: actor.ID, ModelRole: "main"}}}
	chat, err := l.NewGroup(host, "Guest", group, true)
	if err != nil {
		t.Fatal(err)
	}
	v := stateRead(t, l, host, chat.ID)
	if !stateEqual(v.Values, storyObject{"day": 1}) {
		t.Fatal(v.Values)
	}
}
