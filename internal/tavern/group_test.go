package tavern

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"
)

func TestGroupCardTalkativeness(t *testing.T) {
	for value, want := range map[string]float64{"null": .8, "0": 0, "false": 0, "true": 1, "\".75\"": .75, "-2": 0, "14": 1, "\"NaN\"": .5, "\"Infinity\"": .5} {
		c, err := decodeCard("A", []byte(`{"name":"A","talkativeness":`+value+`,"extensions":{"talkativeness":"0.8"}}`))
		if err != nil || c.Talkativeness != want {
			t.Errorf("%s = %g (%v)", value, c.Talkativeness, err)
		}
	}
	lib := Library{dir: t.TempDir()}
	c, err := lib.Import([]byte(`{"spec":"chara_card_v3","data":{"name":"A","extensions":{"talkativeness":"0.7"}}}`))
	if err != nil || c.Talkativeness != .7 {
		t.Fatal(c, err)
	}
	c.Name = "Renamed"
	if err = lib.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	data, _, err := lib.ExportCard(c.ID, false)
	if err != nil || bytes.Count(data, []byte("talkativeness")) != 1 || !bytes.Contains(data, []byte(`"talkativeness":"0.7"`)) {
		t.Fatal(string(data), err)
	}
}

func TestGroupGreetingsAndHistory(t *testing.T) {
	l := Library{dir: t.TempDir()}
	add := func(raw string) Card {
		t.Helper()
		c, err := l.Import([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	host := add(`{"name":"Owner","first_mes":"not a member"}`)
	a := add(`{"name":"A","first_mes":"  {{setvar::word::Ahoy}}{{setglobalvar::boat::Ferry}}{{groupNotMuted}}  "}`)
	b := add(`{"name":"B","alternate_greetings":[" ","{{getvar::word}} {{user}}, {{getglobalvar::boat}} {{group}}"]}`)
	g := Group{Title: "Crew", Activation: "manual", MaxSpeakersPerTurn: 1, Members: []GroupMember{
		{CharacterID: a.ID, ModelRole: "main", Muted: true}, {CharacterID: b.ID, ModelRole: "helper"},
	}}
	chat, err := l.NewGroup(host.ID, " Guest ", g, true)
	if err != nil || len(chat.Messages) != 2 || chat.Messages[0].Content != "B" || chat.Messages[1].Content != "Ahoy Guest, Ferry A, B" || chat.Branches[1].SpeakerID != b.ID {
		t.Fatal(chat, err)
	}
	initial, err := l.Original(host.ID, chat.ID)
	if err != nil || !bytes.Contains(initial, []byte("Ferry")) {
		t.Fatal(err)
	}
	g.Title = "Empty"
	g.Members = []GroupMember{}
	if _, err = l.SetGroup(host.ID, chat.ID, g); err != nil {
		t.Fatal(err)
	}
	reopened := Library{dir: l.dir}
	chat, err = reopened.Change(host.ID, chat.ID, chat.Branches[1].Node, "branch", "{{char}}")
	if err != nil || chat.Title != "Empty" || !reflect.DeepEqual(*chat.Group, g) || chat.Messages[1].Content != "B" || chat.Branches[1].SpeakerID != b.ID || len(chat.Branches[1].Choices) != 2 {
		t.Fatal(chat, err)
	}
	shelf, err := reopened.Shelf()
	if err != nil || len(shelf) != 3 || len(shelf[2].Chats) != 1 || shelf[2].Chats[0].GroupTitle != "Empty" {
		t.Fatal(shelf, err)
	}
	raw, err := reopened.Original(host.ID, chat.ID)
	if err != nil || !bytes.Equal(initial, raw) {
		t.Fatal("branch changed original", err)
	}
}

func TestGroupSettingsRejectInvalidChanges(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	for code, change := range map[string]func(*Group){
		"title":         func(g *Group) { g.Title = " " },
		"activation":    func(g *Group) { g.Activation = "unknown" },
		"limit":         func(g *Group) { g.MaxSpeakersPerTurn = 0 },
		"members":       func(g *Group) { g.Members = append(g.Members, g.Members[0]) },
		"talkativeness": func(g *Group) { g.Members[0].Talkativeness = 1.01 },
		"model":         func(g *Group) { g.Members[0].ModelRole = "other" },
	} {
		g := *chat.Group
		g.Members = append([]GroupMember{}, g.Members...)
		change(&g)
		if _, err := l.SetGroup(host, chat.ID, g); err == nil || err.Error() != "tavern/group-"+code {
			t.Fatalf("%s %v", code, err)
		}
	}
	g := *chat.Group
	g.Members = []GroupMember{{CharacterID: "MISSING", ModelRole: "main"}}
	if _, err := l.NewGroup(host, "", g, false); err == nil || err.Error() != "tavern/group-members" {
		t.Fatal(err)
	}
	unchanged, err := l.Open(host, chat.ID)
	if err != nil || !reflect.DeepEqual(unchanged.Group, chat.Group) {
		t.Fatal(unchanged, err)
	}
	single, err := l.New(host, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.SetGroup(host, single.ID, *chat.Group); err != errNoGroup {
		t.Fatal(err)
	}
}

func groupTurnFixture(t *testing.T, activation string) (*Library, string, Chat) {
	t.Helper()
	lib := &Library{dir: t.TempDir()}
	group := Group{Title: "Test", Activation: activation, MaxSpeakersPerTurn: 3}
	host, err := lib.Import([]byte(`{"name":"Host","description":"DO_NOT_USE_HOST"}`))
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"Alpha", "Beta", "Muted"} {
		card, err := lib.Import([]byte(fmt.Sprintf(`{"spec":"chara_card_v3","data":{
			"name":"%[1]s","description":"DESC_%[1]s",
			"extensions":{"regex_scripts":[
				{"findRegex":"RAW","replaceString":"%[1]s_SAVED","placement":[2]},
				{"findRegex":"SAVED","replaceString":"{{char}}_VIEW","placement":[2],"markdownOnly":true}
			]},
			"character_book":{"entries":[{"keys":["Q"],"enabled":true,"content":"WI_%[1]s"}]}
		}}`, name)))
		if err != nil {
			t.Fatal(err)
		}
		role := "helper"
		if i == 0 {
			role = "main"
		}
		group.Members = append(group.Members, GroupMember{CharacterID: card.ID, ModelRole: role, Muted: i == 2})
	}
	chat, err := lib.NewGroup(host.ID, "User", group, false)
	if err != nil {
		t.Fatal(err)
	}
	return lib, host.ID, chat
}
