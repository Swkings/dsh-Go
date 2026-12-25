package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernPathUsage(cardID, id string) ([]tavern.PathUsage, error) {
	return s.tavern.PathUsage(cardID, id)
}
