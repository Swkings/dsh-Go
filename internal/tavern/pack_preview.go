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
	Events                  *PackEventReview     `json:"events,omitempty"`
	BookConflict            bool                 `json:"bookConflict,omitempty"`
	StateReferencesEligible bool                 `json:"stateReferencesEligible"`
	EventReferencesEligible bool                 `json:"eventReferencesEligible"`
}

type PackEventReview struct {
	Handlers int      `json:"handlers"`
	Issues   []string `json:"issues"`
}

type PackStateReview struct {
	Rules        int      `json:"rules"`
	Replacements int      `json:"replacements"`
	Issues       []string `json:"issues"`
}

func (r *PackStateReview) issue(code string) {
	if !slices.Contains(r.Issues, code) {
		r.Issues = append(r.Issues, code)
	}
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
	if c.events.present {
		view.Events = &PackEventReview{Handlers: len(c.events.handlers), Issues: c.events.issues}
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
			review.issue(issue.code)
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
	// The preview writes its draft inside this transaction. A draft that
	// disables or replaces a protected binding must not expose the old value.
	var prior PackSnapshot
	if target.ChatID != "" && expected.Revision > 0 && len(edits) > 0 {
		prior, err = readPackScope(tx, scope)
		if err != nil {
			return PackSnapshot{}, nil, err
		}
	}
	result, err := updatePackScope(tx, scope, expected, rand.Text(), edits, true)
	if err != nil {
		return PackSnapshot{}, nil, err
	}
	// A global edit has no host card to resolve "card" against.
	if target.Kind == "global" {
		return result.Snapshot, nil, nil
	}
	view, err := l.previewComposition(tx, target, result.Snapshot, prior)
	return result.Snapshot, view, err
}

func (l *Library) previewComposition(tx *sql.Tx, target PackTarget, draft, prior PackSnapshot) (*PackCompositionView, error) {
	dir, err := l.directory(target.CardID)
	if err != nil {
		return nil, err
	}
	data, own, err := l.cardDefinitions(dir)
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
	c.events.checkHost(data, own)
	checkState := c.state.eligible && c.state.executable
	if target.ChatID != "" && (checkState || len(c.events.handlers) > 0) {
		protected, err := priorPackProtection(tx, prior, draft)
		if err != nil {
			return nil, err
		}
		c.protected = c.protected || protected
		c.events.checkBranch(doc, doc.leaf(), c.protected)
	}
	view := c.view()
	if target.ChatID != "" && checkState {
		view.State.checkSaved(doc, c.state, c.protected, own)
	}
	view.BookConflict, err = l.previewPackBooks(tx, target.CardID, doc, group, snapshots)
	return view, err
}

func priorPackProtection(tx *sql.Tx, prior, draft PackSnapshot) (bool, error) {
	if len(prior.Bindings) == 0 {
		return false, nil
	}
	checked := map[PackRef]bool{}
	active := draft.fact()
	for _, b := range draft.Bindings {
		if active.active(b) {
			checked[b.PackRef] = true
		}
	}
	saved := prior.fact()
	for _, b := range prior.Bindings {
		if !saved.active(b) || checked[b.PackRef] {
			continue
		}
		v, err := compositionVersion(tx, b.PackRef)
		if err != nil {
			return false, err
		}
		source := packDefinitionSource{b.BindingID, v.Manifest}
		if source.protected() && newPackDeclaration(v.Manifest, true).problem == "" {
			return true, nil
		}
		checked[b.PackRef] = true
	}
	return false, nil
}

func (r *PackStateReview) checkSaved(doc tree, state packStateComposition, protected bool, own fields) {
	leaf := doc.leaf()
	if protected || doc.protectedBranch(leaf) {
		r.issue("state-protected")
		return
	}
	saved := doc.storyState(leaf)
	if _, ok := doc.savedPackState(leaf); !ok && (own["state"] != nil || !doc.acceptsPackStory(leaf)) {
		host, _, err := projectDirectorCard(nil, own)
		if err != nil || !stateEqual(state.state, storyJSON(own["state"])) || !doc.eventHostState(leaf, host, saved) {
			r.issue("gameplay_state_unavailable")
			return
		}
	}
	// The saved value belongs to the chat, not to any one proposed binding.
	// Never fill missing fields from init, defaults or derivations here.
	vars, ok := storyJSON(saved["messageVariables"]).(storyObject)
	if !ok && saved["messageVariables"] != nil {
		r.issue("message-variables-shape")
	}
	if raw := saved["dshgoStateRuntime"]; raw != nil {
		if issue := stateRuntimeIssue(storyJSON(raw)); issue != nil {
			r.issue(issue["code"].(string))
		}
	}
	value, exists := vars["dshgo"]
	if !exists {
		r.issue("value_missing")
		return
	}
	for _, issue := range stateValidate(state.root, value) {
		r.issue(issue.(storyObject)["code"].(string))
	}
}
