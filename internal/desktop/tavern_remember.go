package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernRemember(cardID, id string) (tavern.RememberPanel, error) {
	return s.tavern.Remember(cardID, id)
}

func (s *Service) TavernSetRemember(cardID, id string, enabled bool, expectedRevision string) error {
	return s.tavern.SetRemember(cardID, id, enabled, expectedRevision)
}

func (s *Service) TavernDecideRemember(cardID, id, proposalID, decision, expectedRevision string) error {
	return s.tavern.DecideRemember(cardID, id, proposalID, decision, expectedRevision)
}
