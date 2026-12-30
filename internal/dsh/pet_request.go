package dsh

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

type PetRequest struct {
	EventID string   `json:"eventId"`
	Kind    string   `json:"kind"`
	Text    string   `json:"text"`
	Choices []string `json:"choices,omitempty"`
}

func petFits(s string, limit int) bool {
	return utf8.RuneCountInString(s) <= limit && strings.TrimSpace(s) != "" && !privacy.UnsafeLabel(s)
}

func petEmpty(value any) bool {
	s, ok := value.(string)
	return value == nil || ok && strings.TrimSpace(s) == ""
}

func (p pendingRequest) petRequest() (*PetRequest, string) {
	open := &PetRequest{EventID: p.EventID, Kind: "open"}
	if p.cancelReply != nil {
		return open, ""
	}
	if p.Type == "approval" && p.pet != nil && p.pet.ctx.Err() == nil {
		return &PetRequest{EventID: p.EventID, Kind: "approval", Text: p.pet.text}, ""
	}
	if p.Type != "question" || len(p.Questions) != 1 {
		return open, ""
	}
	q := obj(p.Questions[0])
	id, text, options := str(q["id"]), str(q["question"]), list(q["options"])
	if strings.TrimSpace(id) == "" || !petFits(text, 120) || q["intent"] != nil || p.explicitChoice(q) || !petEmpty(q["detail"]) ||
		(q["multiSelect"] != nil && q["multiSelect"] != false) || len(options) < 1 || len(options) > 3 {
		return open, ""
	}
	var choices []string
	for _, item := range options {
		option := obj(item)
		label := str(option["label"])
		if !petEmpty(option["description"]) || !petFits(label, 24) || strings.TrimSpace(label) != label || slices.Contains(choices, label) {
			return open, ""
		}
		choices = append(choices, label)
	}
	return &PetRequest{EventID: p.EventID, Kind: "question", Text: text, Choices: choices}, id
}

func (c *Client) PetPending(session string) *PetRequest {
	c.mu.Lock()
	m := c.mux
	c.mu.Unlock()
	if m == nil || session == "" || c.life.Err() != nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var found *PetRequest
	for _, request := range m.pending {
		if request.SessionID == session && (found == nil || request.EventID < found.EventID) {
			found, _ = request.petRequest()
		}
	}
	return found
}

func (c *Client) PetRespond(ctx context.Context, session, eventID, decision string, index int) error {
	if session == "" || eventID == "" || c.life.Err() != nil {
		return errNotPending
	}
	return c.respond(ctx, eventID, decision, nil, session, index)
}

// Recheck under the mux lock, in the same critical section that claims the
// request. The UI supplies only an index into the original question.
func (p pendingRequest) petAnswers(decision string, index int) ([]Answer, error) {
	req, id := p.petRequest()
	switch {
	case req.Kind == "question" && decision == "answer" && index >= 0 && index < len(req.Choices):
		return []Answer{{ID: id, Selected: []string{req.Choices[index]}}}, nil
	case req.Kind == "approval" && (decision == "allowed-once" || decision == "rejected"):
		return nil, nil
	default:
		return nil, errors.New("dsh/invalid-decision")
	}
}
