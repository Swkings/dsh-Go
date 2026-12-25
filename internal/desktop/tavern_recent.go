package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/tavern"
)

func (s *Service) TavernRecent(ctx context.Context, query string) ([]tavern.Recent, error) {
	return s.tavern.Recent(ctx, query)
}
