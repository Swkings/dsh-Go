package tavern

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func initialStateGroup(t *testing.T, l *Library, host, actor string, greetings bool) Chat {
	t.Helper()
	member, err := l.Import([]byte(actor))
	if err != nil {
		t.Fatal(err)
	}
	g := Group{Title: "Crew", Activation: "manual", MaxSpeakersPerTurn: 1,
		Members: []GroupMember{{CharacterID: member.ID, ModelRole: "main"}}}
	chat, err := l.NewGroup(host, "Guest", g, greetings)
	if err != nil {
		t.Fatal(err)
	}
	return chat
}

func TestGroupInitialState(t *testing.T) {
	l, host, _ := directorLibrary(t, stateTurnCard, "")
	chat := initialStateGroup(t, l, host, counterCard, false)
	if len(chat.Messages) != 0 || len(chat.Branches) != 0 {
		t.Fatal("unexpected seed message")
	}
	check := func(id string, node, day int) StateSnapshot {
		t.Helper()
		v := stateRead(t, l, host, id)
		if v.Legacy || !v.Initialized || !v.ValueExists || v.InitialValuesAvailable || v.NodeID != node ||
			v.Writable != (node != 0) || !stateEqual(v.Values, storyObject{"day": day}) {
			t.Fatalf("node %d want saved day %d, got %s (initialized %t)", node, day, v.ValueJSON, v.Initialized)
		}
		return v
	}
	check(chat.ID, 0, 1)
	checkStateRuns(t, l, host, chat.ID)

	// A later change to the host defaults must not reset an empty group.
	dir, err := l.directory(host)
	if err != nil {
		t.Fatal(err)
	}
	if err := save(filepath.Join(dir, "card.json"), []byte(strings.Replace(stateTurnCard, `"default":1`, `"default":42`, 1))); err != nil {
		t.Fatal(err)
	}
	l = &Library{dir: l.dir}
	t.Cleanup(l.Close)
	check(chat.ID, 0, 1)
	roundTrip := func(node, day int) {
		t.Helper()
		data, err := l.Export(host, chat.ID)
		if err != nil {
			t.Fatal(err)
		}
		copy, err := l.New(host, "", string(data))
		if err != nil {
			t.Fatal(err)
		}
		check(copy.ID, node, day)
	}
	roundTrip(0, 1)
	if _, err = l.SendOnly(host, chat.ID, "first"); err != nil {
		t.Fatal(err)
	}
	v := check(chat.ID, 1, 1)
	edit, err := l.SetStateValue(host, chat.ID, v.Revision, "/day", "11")
	if err != nil || !edit.Applied {
		t.Fatal("edit rejected", err)
	}
	// The host's dawn rule runs on the manual edit and on a full reply.
	check(chat.ID, 1, 12)
	actor := chat.Group.Members[0].CharacterID
	reply, err := l.GroupSend(t.Context(), host, chat.ID, "", actor, storyModel(t, "stop"), Channel{}, func(GroupProgress) {})
	if err != nil || len(reply.Branches) != 2 || reply.Branches[1].SpeakerID != actor {
		t.Fatal("wrong group speaker", err)
	}
	check(chat.ID, 2, 13)
	roundTrip(2, 13)
	deleted, err := l.DeleteFrom(host, chat.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	check(chat.ID, 0, 1)
	if _, err := l.UndoDeleteFrom(host, chat.ID, deleted.Token); err != nil {
		t.Fatal(err)
	}
	check(chat.ID, 2, 13)
}

func TestGroupInitialStateBeforeGreetings(t *testing.T) {
	l, host, _ := directorLibrary(t, stateTurnCard, "")
	for _, actor := range []string{counterCard, `{"name":"Quiet","first_mes":"  "}`} {
		chat := initialStateGroup(t, l, host, actor, true)
		if len(chat.Messages) != 0 {
			if _, err := l.DeleteFrom(host, chat.ID, 1); err != nil {
				t.Fatal(err)
			}
		}
		v := stateRead(t, l, host, chat.ID)
		if v.NodeID != 0 || !stateEqual(v.Values, storyObject{"day": 1}) {
			t.Fatal("group root lost host state", v.Values)
		}
	}
}

func TestGroupInitialStateSkipped(t *testing.T) {
	for _, tc := range []struct {
		name, card string
	}{
		{"no schema", `{"name":"Host"}`},
		{"invalid schema", strings.Replace(stateTurnCard, `"type":"object"`, `"allOf":[]`, 1)},
		{"protected host", strings.Replace(stateTurnCard, `"v":1`, `"v":1,"director":{"secretSlots":{}}`, 1)},
		{"protected pack", stateTurnCard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, host, _ := directorLibrary(t, tc.card, "")
			if tc.name == "protected pack" {
				addBound(t, l, PackTarget{Kind: "character", CardID: host}, directorEveryPack(t, l, "guard", `{"director":{"secretSlots":{}}}`))
			}
			chat := initialStateGroup(t, l, host, counterCard, false)
			raw, err := l.Original(host, chat.ID)
			if err != nil || bytes.Contains(raw, []byte("messageVariables")) {
				t.Fatal("unexpected group initialization", err)
			}
		})
	}
	l, host, single := directorLibrary(t, strings.Replace(stateTurnCard, "At anchor", "", 1), "")
	if v := stateRead(t, l, host, single); v.Initialized || !v.InitialValuesAvailable {
		t.Fatal("empty single chat should still only preview defaults")
	}
}

func TestGroupInitialStateMetadata(t *testing.T) {
	l, host, id := directorLibrary(t, stateTurnCard, "")
	path, err := l.path(host, id)
	if err != nil {
		t.Fatal(err)
	}
	meta := fields{"vendor": encoded("kept"), "messageVariables": encoded(storyObject{"other": true})}
	nodes := tree{{Group: &Group{}, Row: fields{"chat_metadata": encoded(meta)}}}
	if err := l.initializeGreetings(path, nodes); err != nil {
		t.Fatal(err)
	}
	want := storyJSON([]byte(`{"vendor":"kept","messageVariables":{"other":true,"dshgo":{"day":1}}}`))
	if !stateEqual(storyJSON(nodes[0].Row["chat_metadata"]), want) {
		t.Fatal("group state should extend existing metadata")
	}
	for _, saved := range []string{`{"messageVariables":{"dshgo":null}}`, `{"messageVariables":null}`, `{"dshgoDirectorProtected":true}`, `{"dshgoPackDefinitionConfigId":"known"}`} {
		nodes[0].Row["chat_metadata"] = []byte(saved)
		if err := l.initializeGreetings(path, nodes); err != nil || string(nodes[0].Row["chat_metadata"]) != saved {
			t.Fatal("overwrote existing state", err)
		}
	}
}
