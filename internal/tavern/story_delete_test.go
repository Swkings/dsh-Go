package tavern

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestStoryDeletePromotesProgress(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprint("pending=", pending), func(t *testing.T) {
			l, card, id := directorLibrary(t, storyCard, "")
			if _, err := l.SetDirector(card, id, true, 10); err != nil {
				t.Fatal(err)
			}
			generated, err := l.Generate(t.Context(), card, id, "go", storyModel(t, "stop"), Channel{}, func(string) {})
			if err != nil {
				t.Fatal(err)
			}
			parent := generated.Branches[len(generated.Branches)-1].Node
			if _, err = l.SendOnly(card, id, "next"); err != nil {
				t.Fatal(err)
			}
			var deleted Deletion
			if pending {
				deleted, err = l.DeleteFrom(card, id, parent+1)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err = l.DeleteMessage(card, id, parent); err != nil {
				t.Fatal(err)
			}
			if pending {
				if _, err = l.UndoDeleteFrom(card, id, deleted.Token); err != nil {
					t.Fatal(err)
				}
				if _, err = l.Change(card, id, parent+1, "select", ""); err != nil {
					t.Fatal(err)
				}
			}
			s, err := l.Director(card, id)
			if err != nil || fmt.Sprint(s.Story["actTurns"]) != "1" {
				t.Fatal("lost inherited progress", err, s.Story)
			}
			if _, err = l.Generate(t.Context(), card, id, "again", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
				t.Fatal(err)
			}
			if s, err = l.Director(card, id); err != nil || s.Story["currentActId"] != "second" {
				t.Fatal(s, err)
			}
		})
	}
}

func TestDirectorProtectionSurvivesDeleteAndExport(t *testing.T) {
	for _, pending := range []bool{false, true} {
		t.Run(fmt.Sprint("pending=", pending), func(t *testing.T) {
			l, card, id := directorLibrary(t, directorCardJSON, "{}\n"+`{"mes":"old","extra":{"dshgo":{"tavernState":{"dshgoSecretRuntime":{"private":"removed ledger"},"variables":{"fact":"private"}}}}}`)
			if _, err := l.SendOnly(card, id, "next"); err != nil {
				t.Fatal(err)
			}
			var deleted Deletion
			var err error
			if pending {
				deleted, err = l.DeleteFrom(card, id, 2)
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, err = l.DeleteMessage(card, id, 1); err != nil {
				t.Fatal(err)
			}
			if pending {
				if _, err = l.UndoDeleteFrom(card, id, deleted.Token); err != nil {
					t.Fatal(err)
				}
				if _, err = l.Change(card, id, 2, "select", ""); err != nil {
					t.Fatal(err)
				}
			}
			data, err := l.Export(card, id)
			if err != nil || strings.Contains(string(data), "removed ledger") {
				t.Fatal("removed ledger was exported", err)
			}
			restored, err := l.New(card, "", string(data))
			if err != nil {
				t.Fatal(err)
			}
			for _, chat := range []string{id, restored.ID} {
				if _, err = l.SetDirector(card, chat, true, 1); !errors.Is(err, errDirectorProtected) {
					t.Fatal("lost protection", err)
				}
			}
		})
	}
}
