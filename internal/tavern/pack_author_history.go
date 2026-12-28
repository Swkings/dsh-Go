package tavern

import (
	"encoding/json"
	"errors"
	"slices"
)

var (
	errDraftSelection  = errors.New("tavern/pack-draft-selection")
	errDraftDependency = errors.New("tavern/pack-draft-dependency")
)

// Both change and book numbers are one-based, in the saved revision's order.
// Do not expose paths, old IDs, values or the identity of another primary.
type PackDraftChange struct {
	Kind      string `json:"kind"`
	Book      int    `json:"book,omitempty"`
	Operation string `json:"operation"`
	DependsOn []int  `json:"dependsOn"`
}

func (d *authorDraftFile) loadHistory(root string) error {
	dir, err := authorBookDir(root)
	if err != nil {
		return err
	}
	raw, err := readAuthorPart(dir, d.History, ".history")
	var history authorHistory
	if err != nil || authorHistoryID(d.Source, raw) != d.History || json.Unmarshal(raw, &history) != nil ||
		d.Primary < 1 || len(history.Steps) != d.Changes || len(history.Bases) == 0 {
		return errPackDraftStale
	}
	for slot := range history.Bases {
		if slot == 0 || slot > len(d.Books) {
			return errPackDraftStale
		}
	}
	d.history = &history
	return nil
}

func (h authorHistory) options(primary int) []PackDraftChange {
	options := make([]PackDraftChange, len(h.Steps))
	for i, ch := range h.Steps {
		item := PackDraftChange{Kind: "other", Operation: "set", DependsOn: ch.Depends}
		if ch.Remove {
			item.Operation = "remove"
		}
		if ch.Slot == -primary {
			item.Kind = "definition"
		} else if ch.Slot > 0 {
			item.Kind, item.Book = "book", ch.Slot
		}
		options[i] = item
	}
	return options
}

// Only this request's in-memory projection changes. Unsaved checkboxes
// cannot affect the full-candidate Save As operations.
func (d *authorDraftFile) replay(req PackDraftRequest) error {
	h := d.history
	if h == nil {
		return errDraftSelection
	}
	selected := make([]bool, len(h.Steps)+1)
	for _, n := range req.ChangeNumbers {
		if n <= 0 || n >= len(selected) || selected[n] {
			return errDraftSelection
		}
		selected[n] = true
	}
	working := map[int]json.RawMessage{}
	for slot, base := range h.Bases {
		if slot == -d.Primary || slot > 0 && slices.Contains(req.BookIDs, authorBookID(req.DraftID, slot-1)) {
			working[slot] = base.JSON
		}
	}
	for i, ch := range h.Steps {
		if !selected[i+1] {
			continue
		}
		for _, n := range ch.Depends {
			if n <= 0 || n > i || !selected[n] {
				return errDraftDependency
			}
		}
		raw, used := working[ch.Slot]
		if !used {
			continue
		}
		if ch.Remove && len(ch.Path) == 0 {
			if ch.Slot >= 0 || len(raw) == 0 {
				return errDraftSelection
			}
			working[ch.Slot] = nil
			continue
		}
		next := authorJSONChange(raw, ch.Path, ch.Value)
		if len(next) == 0 {
			return errDraftSelection
		}
		working[ch.Slot] = next
	}
	for slot, raw := range working {
		if slot < 0 {
			d.Data = encoded(fields{})
			if raw != nil {
				d.Data = encoded(fields{"extensions": encoded(fields{"dshgo": raw})})
			}
			continue
		}
		base := h.Bases[slot]
		book, _ := storyJSON(raw).(storyObject)
		if _, ok := book["entries"]; !ok {
			return errDraftSelection
		}
		if base.Original != nil && stateEqual(book, storyJSON(base.JSON)) {
			raw = base.Original
		}
		d.Books[slot-1] = raw
	}
	return nil
}
