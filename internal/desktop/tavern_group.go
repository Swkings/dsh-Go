package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/tavern"
)

func (s *Service) TavernNewGroup(cardID, user string, group tavern.Group, greetings bool) (tavern.Chat, error) {
	return s.tavern.NewGroup(cardID, user, group, greetings)
}

func (s *Service) TavernSetGroup(cardID, id string, group tavern.Group) (tavern.Chat, error) {
	return s.tavern.SetGroup(cardID, id, group)
}

func (s *Service) TavernGroupSend(ctx context.Context, cardID, id, text, speakerID, requestID string, channel, helper tavern.Channel) (tavern.Chat, error) {
	return s.tavern.GroupSend(ctx, cardID, id, text, speakerID, channel, helper, func(progress tavern.GroupProgress) { s.emit("tavern:"+requestID, progress) })
}

func (s *Service) TavernGroupSendWithListener(ctx context.Context, cardID, id, text, speakerID, requestID, listenerID string, channel, helper tavern.Channel) (tavern.ScriptListenersResult, error) {
	return s.tavern.GroupSendWithListener(ctx, cardID, id, text, speakerID, listenerID, channel, helper, func(progress tavern.GroupProgress) {
		s.emit("tavern:"+requestID, progress)
	})
}

func (s *Service) TavernGroupRegenerate(ctx context.Context, cardID, id string, target int, requestID string, channel, helper tavern.Channel) (tavern.Chat, error) {
	return s.tavern.GroupRegenerate(ctx, cardID, id, target, channel, helper, func(delta string) { s.emit("tavern:"+requestID, delta) })
}
