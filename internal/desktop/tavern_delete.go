package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernDeleteMessage(cardID, id string, target int) (tavern.Chat, error) {
	return s.tavern.DeleteMessage(cardID, id, target)
}

func (s *Service) TavernDeleteFrom(cardID, id string, target int) (tavern.Deletion, error) {
	return s.tavern.DeleteFrom(cardID, id, target)
}

func (s *Service) TavernUndoDeleteFrom(cardID, id, token string) (tavern.Chat, error) {
	return s.tavern.UndoDeleteFrom(cardID, id, token)
}
