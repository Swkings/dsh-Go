package tavern

import (
	"encoding/json"
	"path/filepath"
	"slices"
)

func (l *Library) reviewDraft(cardID, id string, revision int) (string, CardDraft, draftSource, error) {
	dir, err := l.directory(cardID)
	if err != nil {
		return "", CardDraft{}, draftSource{}, err
	}
	d, err := readCardDraft(dir, cardID, id)
	if err != nil || d.Revision != revision {
		return "", CardDraft{}, draftSource{}, errCardDraftStale
	}
	live, err := draftCard(dir, cardID)
	return dir, d, live, err
}

func (d CardDraft) selectChanges(keys []string) (fields, error) {
	proposed := cardFields(d.Proposed)
	chosen := fields{}
	for _, key := range keys {
		if proposed[key] == nil || chosen[key] != nil || !slices.Contains(d.Changes, key) {
			return nil, errDraftSelection
		}
		chosen[key] = proposed[key]
	}
	return chosen, nil
}

// Rebase only the fields the author changed, after showing the newer source.
// This never publishes, even if the original and draft touched the same field.
func (l *Library) RebaseCardDraft(cardID, id string, revision int, currentSource string) (CardDraft, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, d, live, err := l.reviewDraft(cardID, id, revision)
	if err != nil {
		return CardDraft{}, err
	}
	if live.tag != currentSource || live.tag == d.Source {
		return CardDraft{}, errCardDraftStale
	}
	chosen, err := d.selectChanges(d.Changes)
	if err != nil {
		return CardDraft{}, err
	}
	candidate := live.card
	// Unmarshal reuses the backing array, which also belongs to the new base.
	candidate.Alternates = slices.Clone(live.card.Alternates)
	if json.Unmarshal(encoded(chosen), &candidate) != nil {
		return CardDraft{}, errCard
	}
	d.Base, d.Source = live.card, live.tag
	return d.save(dir, candidate)
}

// Read the selected values from the reviewed revision, never the form.
// A copy gets an independent original container without chat, grants or drafts.
func (l *Library) ApplyCardDraft(cardID, id string, revision int, keys []string, asNew bool) (Card, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	dir, d, live, err := l.reviewDraft(cardID, id, revision)
	if err != nil {
		return Card{}, err
	}
	if d.Source != live.tag {
		return Card{}, errCardDraftStale
	}
	selected, err := d.selectChanges(keys)
	if err != nil || len(selected) == 0 {
		return Card{}, errDraftSelection
	}
	raw, err := applyCardFields(live.raw, selected)
	if err != nil {
		return Card{}, err
	}
	if asNew {
		container, err := cardContainer(live.original, raw)
		if err != nil {
			return Card{}, err
		}
		return l.importCard(container)
	}
	result, err := decodeCard(cardID, raw)
	if err != nil {
		return Card{}, err
	}
	if err := save(filepath.Join(dir, "card.json"), raw); err != nil {
		return Card{}, errPackStorage
	}
	return result, nil
}
