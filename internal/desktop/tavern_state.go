package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernAgentRuns(cardID, id string) ([]tavern.AgentRun, error) {
	return s.tavern.AgentRuns(cardID, id)
}

func (s *Service) TavernState(cardID, id string) (tavern.StateSnapshot, error) {
	return s.tavern.State(cardID, id)
}

func (s *Service) TavernSetStateEnabled(cardID, id, revision string, enabled bool) (tavern.StateSnapshot, error) {
	return s.tavern.SetStateEnabled(cardID, id, revision, enabled)
}

func (s *Service) TavernSetStateValue(cardID, id, revision, path, valueJSON string) (tavern.StateEdit, error) {
	return s.tavern.SetStateValue(cardID, id, revision, path, valueJSON)
}
