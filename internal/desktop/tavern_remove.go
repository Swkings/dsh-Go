package desktop

func (s *Service) TavernDeleteChat(cardID, id string) error {
	return s.tavern.DeleteChat(cardID, id)
}

func (s *Service) TavernDeleteCharacter(cardID string) error {
	return s.tavern.DeleteCharacter(cardID)
}
