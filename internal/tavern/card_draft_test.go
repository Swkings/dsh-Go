package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCardDraftReview(t *testing.T) {
	for _, name := range []string{"v1.json", "v2.json", "v3.json", "both.png", "assets.charx"} {
		t.Run(name, func(t *testing.T) {
			l := &Library{dir: t.TempDir()}
			original := cardFixture(t, name)
			card, err := l.Import(original)
			if err != nil {
				t.Fatal(err)
			}
			initial, err := l.OpenCardDraft(card.ID, "")
			if err != nil || initial.ID != "" || initial.Base.Name != card.Name {
				t.Fatal(err)
			}
			edit := card
			edit.Name = "Candidate"
			edit.Description = "Private version"
			edit.Alternates = []string{"First", "Second"}
			draft, err := l.SaveCardDraft("", 0, initial.Source, edit)
			if err != nil || draft.Revision != 1 || len(draft.Changes) != 3 {
				t.Fatal("save", draft.Changes, err)
			}
			reopened := &Library{dir: l.dir}
			items, err := reopened.CardDrafts(card.ID)
			if err != nil || len(items) != 1 || items[0].ID != draft.ID || bytes.Contains(encoded(items), []byte("Private version")) {
				t.Fatal("summary", err)
			}
			again, err := reopened.OpenCardDraft(card.ID, draft.ID)
			if err != nil || again.Current != nil || again.Proposed.Description != edit.Description {
				t.Fatal("reload", err)
			}
			if _, err := reopened.ApplyCardDraft(card.ID, draft.ID, 1, []string{"name", "system_prompt"}, false); !errors.Is(err, errDraftSelection) {
				t.Fatal("unchanged field", err)
			}
			if _, err := reopened.ApplyCardDraft(card.ID, draft.ID, 1, []string{"extensions"}, false); !errors.Is(err, errDraftSelection) {
				t.Fatal("foreign field", err)
			}
			if _, err := reopened.ApplyCardDraft(card.ID, draft.ID, 1, []string{"name", "name"}, false); !errors.Is(err, errDraftSelection) {
				t.Fatal("duplicate field", err)
			}
			if _, err := reopened.ApplyCardDraft(card.ID, draft.ID, 1, nil, false); !errors.Is(err, errDraftSelection) {
				t.Fatal("empty", err)
			}
			other, err := reopened.ApplyCardDraft(card.ID, draft.ID, 1, []string{"name", "alternate_greetings"}, true)
			if err != nil || other.ID == card.ID || other.Name != "Candidate" || other.Description != card.Description || !reflect.DeepEqual(other.Alternates, edit.Alternates) {
				t.Fatal("save as", err)
			}
			if raw, ext, err := l.ExportCard(other.ID, true); err != nil || format(original) != ext || bytes.Contains(raw, []byte("Private version")) || (ext == "charx" && !reflect.DeepEqual(assets(t, raw), assets(t, original))) {
				t.Fatal("container", err)
			}
			if raw, _, err := l.ExportCard(card.ID, false); err != nil || !bytes.Equal(original, raw) {
				t.Fatal("save as modified source", err)
			}
			result, err := l.ApplyCardDraft(card.ID, draft.ID, 1, []string{"description"}, false)
			if err != nil || result.ID != card.ID || result.Name != card.Name || result.Description != edit.Description {
				t.Fatal("apply", err)
			}
			if raw, _, err := l.ExportCard(card.ID, true); err != nil || !bytes.Equal(original, raw) {
				t.Fatal("changed original", err)
			}
			if _, err := l.ApplyCardDraft(card.ID, draft.ID, 1, []string{"name"}, false); !errors.Is(err, errCardDraftStale) {
				t.Fatal("stale source", err)
			}
		})
	}
}

func TestCardDraftConcurrentEdit(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	c, _ := l.Import([]byte(`{"spec":"chara_card_v3","spec_version":"3.0","outer":{"keep":true},"data":{"name":"A","extensions":{"custom":123456789123456789}}}`))
	initial, err := l.OpenCardDraft(c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	edit := c
	edit.Name = "B"
	d, err := l.SaveCardDraft("", 0, initial.Source, edit)
	if err != nil {
		t.Fatal(err)
	}
	edit.Scenario = "sea"
	rev, err := l.SaveCardDraft(d.ID, 1, d.Source, edit)
	if err != nil || rev.ID != d.ID || rev.Revision != 2 {
		t.Fatal(err)
	}
	if _, err = l.SaveCardDraft(d.ID, 1, d.Source, edit); !errors.Is(err, errCardDraftStale) {
		t.Fatal("overwrote a later revision", err)
	}
	if err = l.DeleteCardDraft(c.ID, d.ID, 1); !errors.Is(err, errCardDraftStale) {
		t.Fatal("stale delete", err)
	}
	if _, err = l.ApplyCardDraft(c.ID, d.ID, 1, []string{"name"}, false); !errors.Is(err, errCardDraftStale) {
		t.Fatal("stale apply", err)
	}
	other, _ := l.Import([]byte(`{"name":"Other"}`))
	if _, err = l.OpenCardDraft(other.ID, d.ID); !errors.Is(err, errCardDraftStale) {
		t.Fatal("other card", err)
	}
	c.Description = "live"
	if err = l.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	stale, err := l.OpenCardDraft(c.ID, d.ID)
	if err != nil || stale.Current == nil || stale.Current.Description != "live" {
		t.Fatal("missing conflict", err)
	}
	if _, err = l.RebaseCardDraft(c.ID, d.ID, 2, d.Source); !errors.Is(err, errCardDraftStale) {
		t.Fatal("old confirmation", err)
	}
	fresh, err := l.RebaseCardDraft(c.ID, d.ID, 2, stale.CurrentSource)
	if err != nil || fresh.Revision != 3 || fresh.Base.Description != "live" || fresh.Proposed.Description != "live" || fresh.Proposed.Scenario != "sea" || fresh.Proposed.Name != "B" || fresh.Current != nil {
		t.Fatal("rebase", err)
	}
	if _, err = l.ApplyCardDraft(c.ID, d.ID, 3, []string{"name"}, false); err != nil {
		t.Fatal(err)
	}
	raw, _, _ := l.ExportCard(c.ID, false)
	if !bytes.Contains(raw, []byte("123456789123456789")) || !bytes.Contains(raw, []byte(`"outer":{"keep":true}`)) || bytes.Contains(raw, []byte("sea")) {
		t.Fatal("changed untouched fields")
	}
	if err = l.DeleteCardDraft(c.ID, d.ID, 3); err != nil {
		t.Fatal(err)
	}
	if _, err = l.OpenCardDraft(c.ID, d.ID); !errors.Is(err, errCardDraftStale) {
		t.Fatal("deleted draft", err)
	}
	if _, err = os.Stat(filepath.Join(l.dir, c.ID, "card")); err != nil {
		t.Fatal(err)
	}
}

func TestCardDraftRefreshAlternates(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	c, err := l.Import([]byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"N","alternate_greetings":["A"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	d, err := l.OpenCardDraft(c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	c.Alternates = []string{"draft"}
	draft, err := l.SaveCardDraft("", 0, d.Source, c)
	if err != nil {
		t.Fatal(err)
	}
	c.Alternates = []string{"changed elsewhere"}
	if err = l.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	if _, err = l.SaveCardDraft("", 0, d.Source, c); !errors.Is(err, errCardDraftStale) {
		t.Fatal("stale initial capture", err)
	}
	if _, err = l.ApplyCardDraft(c.ID, draft.ID, 1, []string{"alternate_greetings"}, true); !errors.Is(err, errCardDraftStale) {
		t.Fatal("stale save as", err)
	}
	next, err := l.OpenCardDraft(c.ID, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := l.RebaseCardDraft(c.ID, draft.ID, 1, next.CurrentSource)
	if err != nil || !reflect.DeepEqual(fresh.Base.Alternates, c.Alternates) || !reflect.DeepEqual(fresh.Changes, []string{"alternate_greetings"}) {
		t.Fatal("rebasing changed the base greetings", err)
	}
}

func TestCardDraftContainerChanged(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	c, err := l.Import(cardFixture(t, "assets.charx"))
	if err != nil {
		t.Fatal(err)
	}
	c.Name = "A"
	if err = l.UpdateCard(c); err != nil {
		t.Fatal(err)
	}
	d, err := l.OpenCardDraft(c.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	c.Name = "B"
	draft, err := l.SaveCardDraft("", 0, d.Source, c)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(l.dir, c.ID, "card"), cardFixture(t, "v3.json"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = l.ApplyCardDraft(c.ID, draft.ID, 1, []string{"name"}, true); !errors.Is(err, errCardDraftStale) {
		t.Fatal("replaced assets", err)
	}
}
