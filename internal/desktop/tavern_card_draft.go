package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernCardDrafts(cardID string) ([]tavern.CardDraftInfo, error) {
	return s.tavern.CardDrafts(cardID)
}

func (s *Service) TavernOpenCardDraft(cardID, id string) (tavern.CardDraft, error) {
	return s.tavern.OpenCardDraft(cardID, id)
}

func (s *Service) TavernSaveCardDraft(id string, revision int, source string, proposed tavern.Card) (tavern.CardDraft, error) {
	return s.tavern.SaveCardDraft(id, revision, source, proposed)
}

func (s *Service) TavernRebaseCardDraft(cardID, id string, revision int, currentSource string) (tavern.CardDraft, error) {
	return s.tavern.RebaseCardDraft(cardID, id, revision, currentSource)
}

func (s *Service) TavernApplyCardDraft(cardID, id string, revision int, fields []string, asNew bool) (tavern.Card, error) {
	return s.tavern.ApplyCardDraft(cardID, id, revision, fields, asNew)
}

func (s *Service) TavernDeleteCardDraft(cardID, id string, revision int) error {
	return s.tavern.DeleteCardDraft(cardID, id, revision)
}
