package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func (s *Service) PreviewAttachment(ctx context.Context, id, scope string, seq int64, index int) (dsh.Image, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || scope != target.key {
		return dsh.Image{}, errDisconnected
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	msg, err := c.MessageAt(ctx, id, seq)
	if target.ctx.Err() != nil {
		return dsh.Image{}, errDisconnected
	}
	if err != nil {
		return dsh.Image{}, publicFailure(err)
	}
	if index < 0 || index >= len(msg.Attachments) {
		return dsh.Image{}, errors.New("session/attachment-invalid")
	}
	image, err := c.Attachment(ctx, id, msg.Attachments[index])
	if target.ctx.Err() != nil {
		return dsh.Image{}, errDisconnected
	}
	return image, publicFailure(err)
}
