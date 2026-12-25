package desktop

import (
	"errors"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/google/uuid"
)

func (s *Service) companionWatch(owner *dsh.Client, operation string, body map[string]any) (any, error) {
	id, _ := body["watchId"].(string)
	if uuid.Validate(id) != nil {
		return nil, errors.New("companion/invalid-request")
	}
	key := "companion:signals:" + id
	ack := map[string]any{"watchId": id}
	if operation == "stopSignals" {
		s.detach(key)
		return ack, nil
	}
	if body["consent"] != true {
		return nil, errors.New("companion/forbidden")
	}
	generation, _ := body["generation"].(string)
	if uuid.Validate(generation) != nil {
		return nil, errors.New("companion/invalid-request")
	}
	err := s.subscribe(key, false, func(c *dsh.Client, st *stream) error {
		if c != owner {
			return companionChanged
		}
		return c.WatchCompanionSignals(st.ctx, generation, func(event map[string]any) {
			if st.ctx.Err() == nil {
				s.emit(key, event)
			}
		})
	}, func(err error) {
		s.emit(key, map[string]any{"type": "done", "error": err.Error()})
	})
	return ack, err
}
