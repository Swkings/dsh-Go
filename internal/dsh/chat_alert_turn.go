package dsh

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type alertRead struct {
	cancel context.CancelFunc
	seed   bool
}

type alertOutcome struct {
	id    string
	read  *alertRead
	alert ChatAlert
	err   error
}

func (g *alertGeneration) probe(id string, s *alertSession, seed bool) {
	if s.child || s.read != nil && !s.read.seed {
		return
	}
	s.invalidate()
	ctx, cancel := context.WithCancel(g.ctx)
	read := &alertRead{cancel: cancel, seed: seed}
	s.read, s.pending = read, !seed
	if !seed {
		s.historical = false
	}
	go func() {
		defer cancel()
		result := alertOutcome{id: id, read: read}
		for _, delay := range []time.Duration{0, 250 * time.Millisecond, 1500 * time.Millisecond, 4 * time.Second} {
			if delay > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
			attempt, stop := context.WithTimeout(ctx, 3*time.Second)
			result.alert, result.err = g.client.lastAlertTurn(attempt, id)
			stop()
			if seed || !retryAlertRead(result.err) {
				break
			}
		}
		select {
		case <-ctx.Done():
		case g.outcomes <- result:
		}
	}()
}

func retryAlertRead(err error) bool {
	if e, ok := errors.AsType[*HTTPError](err); ok {
		return e.Status >= 500 || e.Status == 408 || e.Status == 429
	}
	if e, ok := errors.AsType[*RemoteError](err); ok {
		return e.Code == "gateway/internal" || e.retryable
	}
	if e, ok := errors.AsType[*wire.Error](err); ok {
		return e.Retryable
	}
	var network net.Error
	return errors.Is(err, errProtocol) || errors.Is(err, errDisconnected) || errors.As(err, &network)
}

func (g *alertGeneration) settle(r alertOutcome) {
	s := g.sessions[r.id]
	if s.read != r.read {
		return
	}
	s.read = nil
	s.pending = !r.read.seed && retryAlertRead(r.err)
	if r.err != nil {
		return
	}
	s.historical = false
	if r.alert.ID == "" || s.seen == r.alert.ID {
		return
	}
	s.seen = r.alert.ID
	if r.read.seed || s.child || r.alert.Kind == "" {
		return
	}
	s.last = r.alert.ID
	g.emit(r.alert)
}

// A falling status edge is only a hint. Pin both history pages to the same
// projection, including when bookkeeping at the tail requires a wider read.
func (c *Client) lastAlertTurn(ctx context.Context, id string) (ChatAlert, error) {
	raw, err := c.Call(ctx, "session/projections", object{"request": object{"sessionId": id}})
	if err != nil {
		return ChatAlert{}, err
	}
	snapshot := obj(raw)
	values := obj(snapshot["values"])
	// Companion rooms and private diagnostic sessions aren't tasks in the
	// drawer. Their pending prompts still belong to the independent $events path.
	if raw == nil || snapshot["kind"] == "migration-required" || values["subagent"] != nil || InternalPreset(str(values["agentPreset"])) {
		return ChatAlert{}, nil
	}
	cut, ok := integer(snapshot["asOfSeq"])
	if !ok {
		return ChatAlert{}, errProtocol
	}
	if cut < 0 {
		return ChatAlert{}, nil
	}
	for _, limit := range []int{1, 4} {
		page, err := c.Call(ctx, "session/page", object{"request": object{
			"address": object{"kind": "session", "sessionId": id}, "throughSeq": cut, "maxMessages": limit,
		}})
		if err != nil {
			return ChatAlert{}, err
		}
		records, ok := obj(page)["records"].([]any)
		if !ok {
			return ChatAlert{}, errProtocol
		}
		if len(records) == 0 {
			break
		}
		for i := len(records) - 1; i >= 0; i-- {
			event := obj(obj(records[i])["event"])
			seq, ok := integer(event["seq"])
			if !ok || seq < 0 || seq > cut {
				return ChatAlert{}, errProtocol
			}
			switch event["type"] {
			case "turn/start":
				return ChatAlert{}, nil
			case "turn/end":
				reason := obj(obj(event["data"])["reason"])
				alert := ChatAlert{SessionID: id, ID: id + "@" + strconv.FormatInt(seq, 10)}
				switch str(reason["kind"]) {
				case "completed", "max-tokens":
					alert.Kind = "completed"
				case "aborted":
					if obj(reason["reason"])["kind"] != "user" {
						alert.Kind = "stopped"
					}
				case "":
					return ChatAlert{}, errProtocol
				default:
					alert.Kind = "failed"
				}
				return alert, nil
			}
		}
	}
	return ChatAlert{}, nil
}
