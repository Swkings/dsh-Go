package dsh

import (
	"context"
	"errors"
	"time"
)

type Answer struct {
	ID       string   `json:"id"`
	Selected []string `json:"selected"`
	Custom   string   `json:"custom,omitempty"`
}

type pendingRequest struct {
	Event
	visibleAt   time.Time
	attention   string
	cancelReply context.CancelFunc
	pet         *petApproval
}

func (m *mux) retireRequests() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, request := range m.pending {
		if request.cancelReply != nil {
			request.cancelReply()
		}
	}
	clear(m.pending)
}

func (m *mux) hostEvent(ctx context.Context, frame object) {
	wireID := str(frame["eventId"])
	e := Event{SessionID: str(frame["agentId"])}
	switch frame["type"] {
	case "waterfall":
		if wireID == "" || e.SessionID == "" {
			return
		}
		request := obj(frame["request"])
		switch frame["event"] {
		case "approval/request":
			e.Type = "approval"
			e.ToolName = str(request["toolName"])
			e.CallID = str(request["callId"])
			e.Reason = str(request["reason"])
			e.DisplayReason = make(map[string]string)
			for lang, text := range obj(request["displayReason"]) {
				if s := str(text); s != "" {
					e.DisplayReason[lang] = s
				}
			}
		case "user-questions/request":
			e.Type = "question"
			if request["purpose"] == scheduleAuthorization {
				e.Purpose = scheduleAuthorization
			}
			e.Questions = list(request["questions"])
		default:
			return
		}
	case "cancel":
		e.Type = "resolved"
	case "emit":
		switch frame["event"] {
		case "cordis/dynamic-package", "cordis/dynamic-retract", "cordis/request-run", "cordis/request-run-resolved":
			m.invalidatePlugins(&m.cordisWake)
			return
		case "plugin-manager/changed":
			m.invalidatePlugins(&m.pluginsWake)
			m.publish(ctx, "", Event{Type: "commands"})
			return
		}
		if frame["event"] == "commands/change" || frame["event"] == "skills/change" {
			m.publish(ctx, "", Event{Type: "commands"})
			return
		}
		args := list(frame["args"])
		if len(args) == 0 {
			return
		}
		e.SessionID = str(args[0])
		switch {
		case frame["event"] == "goal/activation-changed":
			e.Type = "goal"
			e.SessionID = str(obj(args[0])["sessionId"])
		case frame["event"] == "agent-preset/selected" && e.SessionID != "":
			e.Type = "commands"
		case frame["event"] == "api-session/added", frame["event"] == "api-session/removed":
			if frame["event"] == "api-session/added" {
				row := alertSummaryOf(obj(args[0]))
				m.alertEdge(alertEdge{kind: "added", row: row})
			} else {
				m.alertEdge(alertEdge{kind: "removed", row: alertSummary{id: e.SessionID}})
			}
			// Re-read session/list for subagent routing and search projections.
			e = Event{Type: "sessions"}
		case frame["event"] == "api-session/status" && len(args) > 1:
			e.Type = "status"
			e.Running = args[1] == true
			if _, ok := args[1].(bool); ok {
				m.alertEdge(alertEdge{kind: "status", row: alertSummary{id: e.SessionID, running: e.Running}})
			}
		case frame["event"] == "api-session/error" && len(args) > 1:
			e.Type = "error"
			e.Text = str(args[1])
		default:
			return
		}
	default:
		return
	}
	m.publish(ctx, wireID, e)
}

func (s *subscription) accepts(e Event) bool {
	if s.skills {
		return e.Type == "commands" && (e.SessionID == "" || s.session == e.SessionID)
	}
	if s.sessions {
		return e.Type == "sessions" || e.Type == "status"
	}
	if s.session == "" {
		return false
	}
	// Goal observers share the mux with chat, but never own a prompt or approval.
	if s.goal {
		return s.session == e.SessionID && (e.Type == "goal" || e.Type == "status")
	}
	return e.Type != "goal" && (s.session == e.SessionID || e.Type == "commands" && e.SessionID == "")
}

func (m *mux) publish(ctx context.Context, wireID string, e Event) {
	m.mu.Lock()
	switch e.Type {
	case "question", "approval":
		if _, exists := m.pending[wireID]; exists {
			m.mu.Unlock()
			return
		}
		// A Host's eventId is not unique across connections or even after
		// cancellation. Only this pending occurrence's handle reaches Wails.
		e.EventID = uuid()
		m.pending[wireID] = pendingRequest{
			Event: e, visibleAt: time.Now().Add(attentionDelay), attention: attentionKind(e),
		}
		m.notifyAttentionLocked()
	case "resolved":
		request, ok := m.pending[wireID]
		if !ok || (e.EventID != "" && e.EventID != request.EventID) {
			m.mu.Unlock()
			return
		}
		e.SessionID, e.EventID = request.SessionID, request.EventID
		if request.cancelReply != nil {
			request.cancelReply()
		}
		delete(m.pending, wireID)
		m.notifyAttentionLocked()
	}
	var recipients []*subscription
	for _, s := range m.streams {
		if s.accepts(e) {
			recipients = append(recipients, s)
		}
	}
	m.mu.Unlock()
	for _, s := range recipients {
		s.deliver(ctx, delivery{host: &e})
	}
}

var errNotPending = errors.New("dsh/request-not-pending")

func (c *Client) Respond(ctx context.Context, eventID, decision string, answers []Answer) error {
	return c.respond(ctx, eventID, decision, answers, "", 0)
}

func (c *Client) respond(ctx context.Context, eventID, decision string, answers []Answer, petSession string, index int) error {
	// Answering an old card must never establish a fresh connection.
	c.mu.Lock()
	m := c.mux
	c.mu.Unlock()
	if m == nil {
		return errNotPending
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wireID string
	var pending Event
	m.mu.Lock()
	for id, request := range m.pending {
		if request.EventID == eventID && request.cancelReply == nil {
			if petSession != "" {
				if request.SessionID != petSession {
					break
				}
				var err error
				answers, err = request.petAnswers(decision, index)
				if err != nil {
					m.mu.Unlock()
					return err
				}
			}
			wireID, pending = id, request.Event
			request.cancelReply = cancel
			m.pending[id] = request
			break
		}
	}
	m.mu.Unlock()
	if wireID == "" {
		return errNotPending
	}
	defer func() {
		m.mu.Lock()
		if request, ok := m.pending[wireID]; ok && request.EventID == eventID {
			request.cancelReply = nil
			m.pending[wireID] = request
		}
		m.mu.Unlock()
	}()
	var outcome object
	switch {
	case pending.Type == "approval" && (decision == "allowed-once" || decision == "rejected"):
		outcome = object{"kind": "result", "value": decision}
	case pending.Type == "approval" && decision == "next":
		outcome = object{"kind": "next"}
	case pending.Type == "question" && decision == "answer" && pending.validQuestionChoices(answers):
		for i := range answers {
			if answers[i].Selected == nil {
				answers[i].Selected = []string{}
			}
		}
		outcome = object{"kind": "result", "value": object{"answers": answers}}
	case pending.Type == "question" && decision == "decline":
		outcome = object{"kind": "rejected", "error": object{
			"name": "UserQuestionError", "code": "ASK_CANCELLED", "message": "The user declined to answer this question.",
		}}
	default:
		return errors.New("dsh/invalid-decision")
	}
	_, err := c.Call(ctx, "$events/result", object{"clientId": m.clientID, "eventId": wireID, "outcome": outcome})
	if err == nil {
		m.publish(c.life, wireID, Event{Type: "resolved", EventID: eventID})
	}
	return err
}
