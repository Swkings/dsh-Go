package desktop

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/Swkings/dsh-Go/internal/companionlight"
	"github.com/Swkings/dsh-Go/internal/vault"
)

type companionLight struct {
	mu    sync.Mutex
	store vault.Store
}

var errLightStorage = errors.New("companion-light/storage")

func (s *Service) lightChat(ctx context.Context, operation string, params map[string]any) (any, error) {
	room := &s.light
	// Every write, including a streamed turn, must use the configuration and
	// local conversation the person reviewed. None of this goes to a DSH Host.
	if !room.mu.TryLock() {
		return nil, companionlight.ErrBusy
	}
	defer room.mu.Unlock()
	if room.store == nil {
		return nil, errLightStorage
	}
	archive := companionlight.Archive{Store: room.store}
	h, err := archive.Load()
	if err != nil {
		return nil, errLightStorage
	}
	revision, ok := params["revision"].(string)
	if operation != "lightLoad" && (!ok || revision != h.Revision) {
		return nil, companionlight.ErrChanged
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch operation {
	case "lightLoad":
	case "lightDraft":
		draft, ok := params["draft"].(string)
		if !ok {
			return nil, companionlight.ErrInvalid
		}
		h.Draft = draft
	case "lightClear":
		h.Lines = []companionlight.Line{}
		h.Draft = ""
	case "lightForget":
		if err := h.Configure(h.Mind, true); err != nil {
			return nil, err
		}
	case "lightConfigure":
		api, _ := params["api"].(string)
		base, _ := params["baseURL"].(string)
		model, _ := params["model"].(string)
		key, _ := params["apiKey"].(string)
		mind := companionlight.Mind{API: api, BaseURL: base, Model: model, APIKey: key}
		if err := h.Configure(mind, false); err != nil {
			return nil, err
		}
	case "lightSend":
		id, _ := params["id"].(string)
		draft, _ := params["draft"].(string)
		if id == "" || strings.TrimSpace(draft) == "" {
			return nil, companionlight.ErrInvalid
		}
		if err := s.lightTurn(ctx, h, id, draft); err != nil {
			return nil, err
		}
	default:
		return nil, companionlight.ErrInvalid
	}
	if operation != "lightLoad" {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := archive.Save(ctx, h); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if errors.Is(err, companionlight.ErrChanged) {
				return nil, err
			}
			return nil, errLightStorage
		}
	}
	return map[string]any{
		"revision": h.Revision, "api": h.Mind.API, "baseURL": h.Mind.BaseURL, "model": h.Mind.Model,
		"hasKey": h.Mind.APIKey != "", "lines": h.Lines, "draft": h.Draft,
	}, nil
}

func (s *Service) lightTurn(ctx context.Context, h *companionlight.History, id, draft string) error {
	const persona = "You are the user's companion in DSH Go. Respond naturally in the user's language. You can only see the messages provided here and cannot act on the user's device or Host."
	lines := append(h.Lines, companionlight.Line{Role: "user", Text: draft})
	var reply strings.Builder
	_, err := companionlight.Stream(ctx, h.Mind, persona, lines, func(delta string) {
		reply.WriteString(delta)
		s.emit("companion:light", map[string]string{"id": id, "delta": delta})
	})
	if err != nil {
		return err
	}
	if strings.TrimSpace(reply.String()) == "" {
		return errors.New("companion-light/empty")
	}
	return h.Complete(draft, reply.String())
}
