package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/tavern"
)

func (s *Service) TavernDirector(cardID, id string) (tavern.DirectorState, error) {
	return s.tavern.Director(cardID, id)
}

func (s *Service) TavernSetDirector(cardID, id string, enabled bool, every int) (tavern.DirectorState, error) {
	return s.tavern.SetDirector(cardID, id, enabled, every)
}

func (s *Service) TavernRunDirector(ctx context.Context, cardID, id string, channel tavern.Channel) (tavern.DirectorState, error) {
	return s.tavern.RunDirector(ctx, cardID, id, channel)
}

func (s *Service) TavernSetDirectorMemory(cardID, id string, enabled bool) (tavern.DirectorState, error) {
	return s.tavern.SetDirectorMemory(cardID, id, enabled)
}

func (s *Service) TavernSetDirectorPackPrompts(
	cardID, id string,
	enabled bool,
	expectedRegistry string,
) (tavern.DirectorState, error) {
	return s.tavern.SetDirectorPackPrompts(cardID, id, enabled, expectedRegistry)
}

func (s *Service) TavernSetDirectorPackStateEvents(
	cardID, id string,
	enabled bool,
	expectedRegistry string,
) (tavern.DirectorState, error) {
	return s.tavern.SetDirectorPackStateEvents(cardID, id, enabled, expectedRegistry)
}

func (s *Service) TavernLegacyEventPrompts(cardID, id string) (tavern.LegacyEventQueue, error) {
	return s.tavern.LegacyEventPrompts(cardID, id)
}

func (s *Service) TavernAdoptLegacyEventPrompts(cardID, id, expectedRevision string) (tavern.DirectorState, error) {
	return s.tavern.AdoptLegacyEventPrompts(cardID, id, expectedRevision)
}
