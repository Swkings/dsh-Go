package dsh

import (
	"context"
	"errors"
	"math/big"
	"regexp"
	"strings"
)

type ForkOutcome struct {
	SessionID         string `json:"sessionId"`
	LeftQueued        int    `json:"leftQueued"`
	QueueStateUnknown bool   `json:"queueStateUnknown"`
	TitleFailed       bool   `json:"titleFailed"`
}

var titleNumber = regexp.MustCompile(`^(.*?)(?:\(([0-9]+)\)|（([0-9]+)）)$`)

func forkTitle(title string) string {
	parts := titleNumber.FindStringSubmatch(title)
	if parts == nil {
		return title + " (1)"
	}
	number, _ := new(big.Int).SetString(parts[2]+parts[3], 10)
	number.Add(number, big.NewInt(1))
	if parts[2] == "" {
		return parts[1] + "（" + number.String() + "）"
	}
	return parts[1] + "(" + number.String() + ")"
}

func (c *Client) Fork(ctx context.Context, source string, atSeq *int64) (ForkOutcome, error) {
	return c.fork(ctx, source, atSeq, true)
}

func (c *Client) fork(ctx context.Context, source string, atSeq *int64, bumpTitle bool) (ForkOutcome, error) {
	if c.route(source).parent != "" {
		return ForkOutcome{}, errors.New("session/fork-unavailable")
	}
	request := object{"sessionId": source}
	if atSeq != nil {
		request["atSeq"] = *atSeq
	}
	value, err := c.Call(ctx, "session/fork", object{"request": request})
	if err != nil {
		return ForkOutcome{}, err
	}
	id := str(obj(value)["sessionId"])
	if id == "" || id == source {
		return ForkOutcome{}, errProtocol
	}

	// The fork already exists. Reporting cleanup failure as a failed fork
	// would encourage a second write, creating another conversation.
	result := ForkOutcome{SessionID: id}
	values, err := c.inboxValues(ctx, id)
	if err != nil {
		result.QueueStateUnknown = true
		return result, nil
	}
	inbox := obj(values["inbox"])
	for _, key := range inboxSlots {
		for _, entry := range list(inbox[key]) {
			item := str(obj(entry)["id"])
			if item == "" {
				result.LeftQueued++
				continue
			}
			_, err := c.changeInbox(ctx, id, item, object{"kind": "remove"})
			if err != nil {
				if remote, ok := errors.AsType[*RemoteError](err); !ok || remote.Code != "session/queue-item-not-found" {
					result.LeftQueued++
				}
			}
		}
	}
	if title := str(values["title"]); bumpTitle && strings.TrimSpace(title) != "" {
		result.TitleFailed = c.Rename(ctx, id, forkTitle(title)) != nil
	}
	return result, nil
}

// A turn may contain several model steps. Only the last text reply before
// a non-error turn/end can branch, and the cut includes that end record.
type forkCandidate struct {
	reply *Message
	turn  int64
	last  int64
}

func (f *forkCandidate) observe(e object, seq int64, message *Message) *Message {
	if f.reply != nil && f.last+1 != seq {
		f.reply = nil
	}
	f.last = seq
	data := obj(e["data"])
	turn, _ := integer(data["turn"])
	switch e["type"] {
	case "assistant/message":
		f.reply = nil
		if message != nil && strings.TrimSpace(message.Text) != "" {
			for _, part := range list(obj(data["message"])["content"]) {
				if obj(part)["type"] == "text" && strings.TrimSpace(str(obj(part)["text"])) != "" {
					f.reply = message
					f.turn = turn
					break
				}
			}
		}
	case "turn/start", "tool/call", "tool/result", "llm/retry":
		f.reply = nil
	case "turn/end":
		last := f.reply
		f.reply = nil
		reason := str(obj(data["reason"])["kind"])
		if last != nil && turn == f.turn && reason != "" && reason != "error" {
			reply := *last
			reply.ForkSeq = &seq
			return &reply
		}
	}
	return nil
}
