package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernRolls(cardID, id string) (tavern.RollPanel, error) {
	return s.tavern.Rolls(cardID, id)
}

func (s *Service) TavernSetRolls(cardID, id string, enabled bool, expectedRevision string) error {
	return s.tavern.SetRolls(cardID, id, enabled, expectedRevision)
}
