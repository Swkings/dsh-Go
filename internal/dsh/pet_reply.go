package dsh

import (
	"context"
	"errors"
	"time"
)

var (
	errPetReplyAbsent = errors.New("dsh/pet-reply-absent")
	errPetReplyReady  = errors.New("dsh/pet-reply-ready")
)

// PetReply follows one admitted prompt until it settles or ctx expires.
// It never takes ownership of the foreground chat's approvals.
func (c *Client) PetReply(ctx context.Context, id, requestID string) (string, error) {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	address := c.address(id)
	if id == "" || requestID == "" || address["kind"] != "session" {
		return "", nil
	}
	request := object{"address": address, "maxMessages": 500, "turnWindow": object{"minMessages": 50, "minTurns": 2}}
	reply := petReplyTurn{requestID: requestID, seq: -1}
	for failures := 0; ; failures++ {
		follow, stop := context.WithCancelCause(ctx)
		var timer *time.Timer
		opened := false
		// A session filter also delivers api-session/status. A running
		// edge may precede the next turn/start in the durable log.
		err := c.stream(follow, "session/follow", object{"request": request}, nil, id, func(d delivery) error {
			if d.host != nil {
				if d.host.Type == "error" || d.host.Type == "status" && d.host.Running && reply.text != "" {
					return errPetReplyAbsent
				}
				return nil
			}
			item := obj(d.item)
			switch {
			case item["type"] == "snapshot":
				// Never let the settle timer expire during a history repair.
				if timer != nil {
					return errGap
				}
				if err := c.petReplySnapshot(follow, id, item, &reply); err != nil {
					return err
				}
				opened = true
			case !opened:
				return errGap
			case item["type"] == "assistant-stream" && obj(item["frame"])["type"] == "start" && reply.text != "":
				return errPetReplyAbsent
			case item["type"] == "event":
				if err := reply.observe(obj(item["event"])); err != nil {
					return err
				}
				failures = 0
			}
			if reply.text != "" && timer == nil {
				timer = time.AfterFunc(1500*time.Millisecond, func() { stop(errPetReplyReady) })
			}
			return nil
		})
		if timer != nil {
			timer.Stop()
		}
		stop(nil)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, context.Canceled) && context.Cause(follow) == errPetReplyReady {
			return reply.text, nil
		}
		if errors.Is(err, errPetReplyAbsent) {
			return "", nil
		}
		if err == nil {
			err = errDisconnected
		}
		if failures >= 5 || !errors.Is(err, errDisconnected) && !errors.Is(err, errGap) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(250 * time.Millisecond << failures):
		}
	}
}

func (c *Client) petReplySnapshot(ctx context.Context, id string, item object, reply *petReplyTurn) error {
	cursor, ok := integer(item["cursor"])
	header := obj(item["header"])
	if !ok || cursor < reply.seq || header["id"] != nil && header["id"] != id {
		return errProtocol
	}
	if reply.seq >= 0 {
		if err := c.fillSnapshot(ctx, id, reply.seq, item); err != nil {
			return err
		}
	}
	records, ok := item["records"].([]any)
	if !ok || cursor < int64(len(records))-1 {
		return errProtocol
	}
	next := *reply
	if next.seq < 0 {
		next.seq = cursor - int64(len(records))
	}
	for _, record := range records {
		if err := next.observe(obj(obj(record)["event"])); err != nil {
			return err
		}
	}
	if next.seq != cursor {
		return errGap
	}
	if next.text != "" && obj(item["assistantStream"])["activeAttempt"] != nil {
		return errPetReplyAbsent
	}
	*reply = next
	return nil
}

type petReplyTurn struct {
	requestID            string
	seq, turn            int64
	open, other, matched bool
	candidate            forkCandidate
	text                 string
}

func (r *petReplyTurn) observe(event object) error {
	seq, ok := integer(event["seq"])
	if !ok {
		return errProtocol
	}
	if seq <= r.seq {
		return nil
	}
	if seq != r.seq+1 {
		return errGap
	}
	r.seq = seq
	data := obj(event["data"])
	turn, valid := integer(data["turn"])
	switch event["type"] {
	case "turn/start":
		if r.matched {
			return errPetReplyAbsent
		}
		r.turn, r.open, r.other = turn, valid, false
	case "user/message":
		// The receipt has no turn number. Other real prompts in the
		// same turn make the response ambiguous, unlike injected context.
		source := obj(data["source"])
		if source["kind"] == "user" {
			if r.matched {
				return errPetReplyAbsent
			}
			if source["rpcId"] != r.requestID {
				r.other = true
			} else if !r.open || r.other || !ownForkPrompt(event) {
				return errPetReplyAbsent
			} else {
				r.matched = true
			}
		}
	case "turn/end":
		r.open = false
	}
	if !r.matched {
		return nil
	}
	var message *Message
	if event["type"] == "assistant/message" {
		if !valid || turn != r.turn || !r.open {
			return errPetReplyAbsent
		}
		message = durableMessage(event, seq)
		for _, part := range list(obj(data["message"])["content"]) {
			if obj(part)["type"] == "tool-call" {
				message = nil
				break
			}
		}
	}
	final := r.candidate.observe(event, seq, message)
	if event["type"] == "turn/end" {
		reason := obj(data["reason"])["kind"]
		if !valid || turn != r.turn || final == nil || reason != "completed" && reason != "max-tokens" {
			return errPetReplyAbsent
		}
		r.text = final.Text
	}
	return nil
}
