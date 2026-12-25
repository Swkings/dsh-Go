package tavern

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPersonaLibrary(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	if got, err := lib.Personas(); err != nil || got.DefaultPersonaID != "" || len(got.Personas) != 0 {
		t.Fatal(got, err)
	}
	p, err := lib.SavePersona(Persona{Name: "Rei", Description: "  Guide {{user}}  ", DescriptionPosition: 1})
	if err != nil || !idPattern.MatchString(p.ID) || p.DescriptionPosition != 0 {
		t.Fatal(p, err)
	}
	other, err := lib.SavePersona(Persona{Name: "Ana", DescriptionPosition: 3})
	if err != nil || other.ID == p.ID {
		t.Fatal(other, err)
	}
	if err := lib.SetDefaultPersona(p.ID); err != nil {
		t.Fatal(err)
	}
	fresh := Library{dir: lib.dir}
	got, err := fresh.Personas()
	if err != nil || !slices.Equal(got.Personas, []Persona{other, p}) || got.DefaultPersonaID != p.ID {
		t.Fatal(got, err)
	}
	if got, err := fresh.defaultPersona(); err != nil || got != p || got.Description != "  Guide {{user}}  " {
		t.Fatal(got, err)
	}
	for _, id := range []string{"../default", "MISSING"} {
		if _, err := fresh.SavePersona(Persona{ID: id}); !errors.Is(err, errPersona) {
			t.Fatal(err)
		}
		if !errors.Is(fresh.SetDefaultPersona(id), errPersona) || !errors.Is(fresh.DeletePersona(id), errPersona) {
			t.Fatal("unknown id accepted")
		}
	}
	if err := fresh.DeletePersona(other.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := fresh.defaultPersona(); err != nil || got != p {
		t.Fatal(got, err)
	}
	if err := fresh.SetDefaultPersona(""); err != nil {
		t.Fatal(err)
	}
	if got, err := fresh.Personas(); err != nil || got.DefaultPersonaID != "" || !slices.Equal(got.Personas, []Persona{p}) {
		t.Fatal(got, err)
	}
}

func TestPersonaSnapshot(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"name":"Guide","first_mes":"Hello {{user}} · {{persona}}"}`))
	if err != nil {
		t.Fatal(err)
	}
	p, err := lib.SavePersona(Persona{Name: "Rei", Description: "pilot"})
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetDefaultPersona(p.ID); err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "", "")
	if err != nil || chat.User != p.Name || len(chat.Messages) != 1 || chat.Messages[0].Content != "Hello Rei · pilot" {
		t.Fatal(chat, err)
	}
	g := Group{Title: "Flight", Activation: "manual", MaxSpeakersPerTurn: 1, Members: []GroupMember{{CharacterID: card.ID, ModelRole: "main"}}}
	group, err := lib.NewGroup(card.ID, "", g, true)
	if err != nil || group.User != p.Name || len(group.Messages) != 1 || group.Messages[0].Content != "Hello Rei · pilot" {
		t.Fatal(group, err)
	}
	other, err := lib.New(card.ID, "Alex", "")
	if err != nil || other.User != "Alex" {
		t.Fatal(other, err)
	}
	if got, err := lib.SetPrompts(card.ID, other.ID, PromptChoice{Persona: p}); err != nil || got.Choice.Persona != p || got.DefaultPersonaID != p.ID {
		t.Fatal(got, err)
	}
	edited, err := lib.SavePersona(Persona{ID: p.ID, Name: "Sky", DescriptionPosition: 4})
	if err != nil || edited.ID != p.ID || edited.Description != "" || edited.DescriptionPosition != 4 {
		t.Fatal(edited, err)
	}
	if got, err := lib.defaultPersona(); err != nil || got != edited {
		t.Fatal(got, err)
	}
	snapshot := p
	snapshot.ID = ""
	check := func() {
		t.Helper()
		for _, id := range []string{chat.ID, group.ID, other.ID} {
			got, err := lib.Prompts(card.ID, id)
			if err != nil || got.User != p.Name || got.Choice.Persona != snapshot {
				t.Fatal(got, err)
			}
		}
	}
	check()
	if err := lib.DeletePersona(p.ID); err != nil {
		t.Fatal(err)
	}
	check()
	if got, err := lib.Personas(); err != nil || len(got.Personas) != 0 || got.DefaultPersonaID != "" {
		t.Fatal(got, err)
	}
	if got, err := lib.SetPrompts(card.ID, other.ID, PromptChoice{}); err != nil || got.User != "Alex" {
		t.Fatal(got, err)
	}
}

func TestPersonaRejectInvalidRecord(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	p, err := lib.SavePersona(Persona{Name: "Rei"})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(lib.dir, "personas", p.ID+".json")
	if err := os.WriteFile(path, []byte(`{"id":"ANOTHER"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Personas(); !errors.Is(err, errPersona) {
		t.Fatal(err)
	}
	if _, err := lib.SavePersona(p); !errors.Is(err, errPersona) {
		t.Fatal(err)
	}
	if !errors.Is(lib.DeletePersona(p.ID), errPersona) {
		t.Fatal("corrupt record removed")
	}
}
