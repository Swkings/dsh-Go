package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type RuntimeSettings struct {
	Connection string             `json:"connection"`
	Fields     []dsh.RuntimeField `json:"fields"`
}

func (s *Service) ReadRuntimeSettings(ctx context.Context) (*RuntimeSettings, error) {
	c, connection, err := s.clientConnection()
	if err != nil {
		return nil, err
	}
	fields, err := c.RuntimeFields(ctx)
	if err != nil {
		return nil, err
	}
	return &RuntimeSettings{connection, fields}, nil
}

func (s *Service) EditRuntimeSetting(ctx context.Context, connection string, edit dsh.RuntimeEdit) (*RuntimeSettings, error) {
	c, current, err := s.clientConnection()
	if err != nil {
		return nil, err
	}
	if connection != current {
		return nil, errProfileStale
	}
	fields, err := c.EditRuntime(ctx, edit)
	if err != nil {
		return nil, err
	}
	return &RuntimeSettings{current, fields}, nil
}
