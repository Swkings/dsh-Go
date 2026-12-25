package desktop

import "context"

func (s *Service) Remote(ctx context.Context, command map[string]any) (map[string]any, error) {
	c, err := s.computer(ctx)
	if err != nil {
		return nil, err
	}
	return c.Remote(ctx, command)
}
