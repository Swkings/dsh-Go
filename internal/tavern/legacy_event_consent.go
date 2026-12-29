package tavern

import (
	"crypto/sha256"
	"fmt"
)

// Only an explicit preview returns text. The director panel gets a count.
type LegacyEventQueue struct {
	Revision string   `json:"revision"`
	Prompts  []string `json:"prompts"`
}

func (t tree) legacyEventRows(leaf int) []storyObject {
	saved := t.storyState(leaf)
	id, _ := storyJSON(saved[packConfigKey]).(string)
	s := t[0].PackStates[id]
	if s.LegacyCheck == "" || !t.verifiedLegacyQueue(leaf, s.LegacyCheck, saved[packRuntimeKey]) {
		return nil
	}
	for i := leaf; i != 0; i = t[i].Parent {
		// Cancellation or a new grant must not revive previously adopted rows.
		if len(t[i].PackPromptProof) != 0 {
			return nil
		}
		if t[i].LegacyPromptCheck != "" {
			break
		}
	}
	root, _ := storyJSON(saved[packRuntimeKey]).(storyObject)
	bindings, _ := root["bindings"].(storyObject)
	return legacyQueueRows(s, bindings)
}

type legacyEventReview struct {
	queue  LegacyEventQueue
	path   string
	doc    tree
	proofs []string
}

// The exact branch and both grants are part of the decision. Review never
// changes the ledger, creates a grant or sends anything to a provider.
func (l *Library) reviewLegacyEvents(cardID, id string) (legacyEventReview, error) {
	var review legacyEventReview
	if l.busy[id] {
		return review, errShelfBusy
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return review, err
	}
	t, err := readTree(path)
	if err != nil {
		return review, err
	}
	if t[0].Director == nil || !t[0].Director.Enabled {
		return review, errPackPromptsUnavailable
	}
	host, err := l.hostGameplay(path, t)
	if err != nil {
		return review, err
	}
	leaf := t.leaf()
	c := host.events.admitted(t, leaf)
	if c.native == nil || c.stateGrant == "" || c.promptGrant == "" {
		return review, errPackPromptsUnavailable
	}
	pending := t.legacyEventRows(leaf)
	if len(pending) == 0 {
		return review, errPackPromptsUnavailable
	}
	review.path, review.doc = path, t
	for _, p := range pending {
		review.queue.Prompts = append(review.queue.Prompts, p["text"].(string))
		review.proofs = append(review.proofs, c.promptProof(p))
	}
	proof := encoded([]any{cardID, id, leaf, t[0].Revision, host.events.registry(c), t.storyState(leaf), review.proofs})
	review.queue.Revision = fmt.Sprintf("%x", sha256.Sum256(proof))
	return review, nil
}

func (l *Library) LegacyEventPrompts(cardID, id string) (LegacyEventQueue, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	review, err := l.reviewLegacyEvents(cardID, id)
	return review.queue, err
}

func (l *Library) AdoptLegacyEventPrompts(cardID, id, expectedRevision string) (DirectorState, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	review, err := l.reviewLegacyEvents(cardID, id)
	if err != nil {
		return DirectorState{}, err
	}
	if review.queue.Revision != expectedRevision {
		return DirectorState{}, errPackPromptsStale
	}
	t := review.doc
	t[t.leaf()].PackPromptProof = review.proofs
	if save(review.path+".tree", encoded(t)) != nil {
		return DirectorState{}, errShelfStorage
	}
	return l.directorState(review.path, t)
}
