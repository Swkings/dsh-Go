package tavern

import (
	"crypto/rand"
	"database/sql"
	"slices"
)

// The panel reports resolution, never the definitions, their paths or values.
type PackCompositionView struct {
	Rows                    []PackCompositionRow `json:"rows"`
	State                   *PackStateReview     `json:"state,omitempty"`
	BookConflict            bool                 `json:"bookConflict,omitempty"`
	StateReferencesEligible bool                 `json:"stateReferencesEligible"`
	EventReferencesEligible bool                 `json:"eventReferencesEligible"`
}

type PackStateReview struct {
	Rules        int      `json:"rules"`
	Replacements int      `json:"replacements"`
	Issues       []string `json:"issues"`
}

type PackCompositionRow struct {
	BindingID  string   `json:"bindingId"`
	Name       string   `json:"name"`
	Scope      string   `json:"scope"`
	Definition bool     `json:"definition"`
	WorldInfo  bool     `json:"worldInfo"`
	Regex      bool     `json:"regex"`
	References int      `json:"references"`
	Resolved   int      `json:"resolved"`
	Cast       int      `json:"cast"`
	Issues     []string `json:"issues"`
}

func (c packComposition) view() *PackCompositionView {
	view := &PackCompositionView{
		Rows: []PackCompositionRow{}, StateReferencesEligible: c.stateReferencesEligible,
		EventReferencesEligible: c.eventReferencesEligible,
	}
	if c.state.present {
		view.State = c.reviewState()
	}
	for _, r := range c.rows {
		item := PackCompositionRow{
			BindingID: r.bindingID, Name: r.name, Scope: r.scope.Kind,
			Definition: r.definition && r.eligible, WorldInfo: r.worldInfo, Regex: r.regex,
			References: len(r.references), Cast: len(r.cast), Issues: r.issues,
		}
		for _, ref := range r.references {
			if ref.resolved {
				item.Resolved++
			}
		}
		view.Rows = append(view.Rows, item)
	}
	return view
}

func (c *packComposition) reviewState() *PackStateReview {
	review := &PackStateReview{}
	for _, field := range c.state.fields {
		if len(field.shadowed) > 0 {
			review.Replacements++
		}
	}
	for _, rule := range c.state.rules {
		if rule.eligible {
			review.Rules++
		}
	}
	byID := map[string]*composedPack{}
	for i := range c.rows {
		byID[c.rows[i].bindingID] = &c.rows[i]
	}
	for _, issues := range [][]packStateIssue{c.state.conflicts, c.state.issues} {
		for _, issue := range issues {
			if row := byID[issue.bindingID]; row != nil {
				row.issue(issue.code)
			}
			if !slices.Contains(review.Issues, issue.code) {
				review.Issues = append(review.Issues, issue.code)
			}
		}
	}
	return review
}

func (l *Library) previewPackScope(store packStore, target PackTarget, scope PackScope, expected PackRevision, edits []PackEdit) (PackSnapshot, *PackCompositionView, error) {
	tx, err := store.db.Begin()
	if err != nil {
		return PackSnapshot{}, nil, errPackStorage
	}
	defer tx.Rollback()
	result, err := updatePackScope(tx, scope, expected, rand.Text(), edits, true)
	if err != nil {
		return PackSnapshot{}, nil, err
	}
	// A global edit has no host card to resolve "card" against.
	if target.Kind == "global" {
		return result.Snapshot, nil, nil
	}
	view, err := l.previewComposition(tx, target, result.Snapshot)
	return result.Snapshot, view, err
}

func (l *Library) previewComposition(tx *sql.Tx, target PackTarget, draft PackSnapshot) (*PackCompositionView, error) {
	dir, err := l.directory(target.CardID)
	if err != nil {
		return nil, err
	}
	_, own, err := l.cardDefinitions(dir)
	if err != nil {
		return nil, err
	}
	card := storyObject{}
	for key, raw := range own {
		card[key] = storyJSON(raw)
	}
	var group *groupRoster
	doc := tree{{}}
	if target.ChatID != "" {
		path, err := l.path(target.CardID, target.ChatID)
		if err != nil {
			return nil, err
		}
		doc, err = readTree(path)
		if err != nil {
			return nil, err
		}
		group, err = l.roster(doc[0].Group)
		if err != nil {
			return nil, err
		}
	}
	keys := packScopes(target.CardID, target.ChatID, group)
	var roster []string
	if group != nil {
		roster = []string{}
		for _, key := range keys {
			if key.Kind == "character" {
				roster = append(roster, key.TargetID)
			}
		}
		// A host outside the roster can supply definitions, not group lore.
		if !slices.Contains(roster, target.CardID) {
			keys = append(keys, PackScope{"character", target.CardID})
		}
	}
	snapshots := make([]PackSnapshot, len(keys))
	for i, key := range keys {
		if key == draft.Scope {
			snapshots[i] = draft
			continue
		}
		snapshots[i], err = readPackScope(tx, key)
		if err != nil {
			return nil, err
		}
	}
	c, err := composePacks(tx, target.CardID, target.CardID, card, snapshots, roster)
	if err != nil {
		return nil, err
	}
	view := c.view()
	view.BookConflict, err = l.previewPackBooks(tx, target.CardID, doc, group, snapshots)
	return view, err
}
