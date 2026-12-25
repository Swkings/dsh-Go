package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/google/uuid"
)

// Held under chatScope.write. Only the saved edit can authorize one prompt.
type timelineNotice struct {
	id      string
	control bool
}

var errTimelineBusy = errors.New("timeline/busy")

func (s *Service) TimelineEdit(ctx context.Context, id, scope string, input map[string]any) (*dsh.TimelineResult, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return nil, errDisconnected
	}
	if !target.write.TryLock() {
		return nil, errTimelineBusy
	}
	defer target.write.Unlock()
	data, err := json.Marshal(input)
	var edit dsh.TimelineEdit
	if err != nil || json.Unmarshal(data, &edit) != nil || edit.Action == "delivery" {
		return nil, dsh.ErrTimelineEdit
	}
	if (edit.Action == "import" || edit.Action == "remove") && target.running.Load() {
		return nil, errTimelineBusy
	}
	edit.ID = uuid.NewString()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	result, err := c.EditTimeline(ctx, id, edit)
	if target.ctx.Err() != nil {
		return nil, errDisconnected
	}
	if err != nil || result == nil {
		return nil, publicFailure(err)
	}
	if result.Dispatch || result.Action == "annotate" && result.Annotation.Reply == nil {
		target.notice = timelineNotice{id: result.Annotation.ID, control: result.Action == "control"}
	}
	return result, nil
}

func (s *Service) TimelineNotify(ctx context.Context, id, scope, annotationID, text string) (string, error) {
	c, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return "", errDisconnected
	}
	if !target.write.TryLock() {
		return "", errTimelineBusy
	}
	defer target.write.Unlock()
	notice := target.notice
	if notice.id == "" || notice.id != annotationID || strings.TrimSpace(text) == "" {
		return "", dsh.ErrTimelineEdit
	}
	target.notice = timelineNotice{}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	delivery := "unknown"
	if c.NotifyTimeline(ctx, id, text, target.running.Load()) {
		delivery = "accepted"
	}
	if notice.control {
		// A lost response can follow successful admission. Record uncertainty
		// without ever resending the prompt or claiming that work has stopped.
		receipt, err := c.EditTimeline(ctx, id, dsh.TimelineEdit{Action: "delivery", ID: notice.id, Delivery: delivery})
		if err != nil || receipt == nil {
			return "receiptFailed", nil
		}
	}
	return delivery, nil
}
