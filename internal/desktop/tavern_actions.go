package desktop

import (
	"context"
	"github.com/Swkings/dsh-Go/internal/tavern"
)

func (s *Service) TavernSendOnly(cardID, id, text string) (tavern.Chat, error) {
	return s.tavern.SendOnly(cardID, id, text)
}

func (s *Service) TavernNarrate(cardID, id, text string, speaker *string) (tavern.Chat, error) {
	return s.tavern.Narrate(cardID, id, text, speaker)
}

func (s *Service) TavernContinueReply(ctx context.Context, cardID, id string, target int, requestID string, channel, helper tavern.Channel) (tavern.Chat, error) {
	return s.tavern.ContinueReply(ctx, cardID, id, target, channel, helper, func(delta string) { s.emit("tavern:"+requestID, delta) })
}

func (s *Service) TavernImpersonate(ctx context.Context, cardID, id, requestID string, channel tavern.Channel) (string, error) {
	return s.tavern.Impersonate(ctx, cardID, id, channel, func(delta string) { s.emit("tavern:"+requestID, delta) })
}
