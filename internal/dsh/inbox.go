package dsh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

type Inbox struct {
	Scope      string      `json:"scope"`
	Supported  bool        `json:"supported"`
	Items      []InboxItem `json:"items"`
	ReadFailed bool        `json:"readFailed"`
}

type InboxItem struct {
	ID          string `json:"id"`
	Revision    string `json:"revision"`
	Slot        string `json:"slot"`
	Text        string `json:"text"`
	Attachments int    `json:"attachments"`
	Human       bool   `json:"human"`
	Background  bool   `json:"background"`
}

var inboxSlots = [...]string{"next-step", "next-turn"}

// Fork cleanup needs the raw rows too, including engine notices which are
// deliberately excluded from the interactive list.
func (c *Client) inboxValues(ctx context.Context, id string) (object, error) {
	v, err := c.Call(ctx, "session/projections", object{"request": object{"sessionId": id}})
	if err != nil {
		return nil, err
	}
	snapshot := obj(v)
	values := obj(snapshot["values"])
	if values == nil || snapshot["kind"] == "migration-required" {
		return nil, errProtocol
	}
	return values, nil
}

func (c *Client) changeInbox(ctx context.Context, id, itemID string, action object) (any, error) {
	return c.Call(ctx, "session/updateQueue", object{"request": object{"sessionId": id, "itemId": itemID, "action": action}})
}

func (c *Client) SessionInbox(ctx context.Context, id string) (Inbox, error) {
	if id == "" || c.route(id).parent != "" {
		return Inbox{}, nil
	}
	values, err := c.inboxValues(ctx, id)
	if EndpointAbsent(err, "session/projections") {
		return Inbox{}, nil
	}
	if err != nil {
		return Inbox{}, err
	}
	if values["subagent"] != nil || values["inbox"] == nil {
		return Inbox{}, nil
	}
	queues := obj(values["inbox"])
	result := Inbox{Supported: true, Items: []InboxItem{}}
	seen := map[string]bool{}
	for _, slot := range inboxSlots {
		entries, ok := queues[slot].([]any)
		if !ok {
			return Inbox{}, errProtocol
		}
		for _, raw := range entries {
			row := obj(raw)
			key := str(row["id"])
			if key == "" || seen[key] {
				return Inbox{}, errProtocol
			}
			seen[key] = true
			kind := str(obj(row["source"])["kind"])
			switch kind {
			case "user-approval", "plan-mode", "working-directory", "cordis-host-runner", "subagent-settled",
				"agent-message", "team-message", "goal", "schedule", "user-question-reply", "tool-goal", "ptc-mode":
				continue
			}
			item := InboxItem{ID: key, Slot: slot, Human: kind == "user" && row["role"] == "user", Background: kind == "tool-jobs"}
			if !item.Background {
				var text strings.Builder
				for _, part := range list(row["content"]) {
					p := obj(part)
					if value, ok := p["text"].(string); p["type"] == "text" && ok {
						text.WriteString(value)
					} else {
						item.Attachments++
					}
				}
				item.Text = text.String()
			}
			// An edit preserves the occurrence ID. Compare the exact row and queue
			// again before dispatch to catch edits and moves by other devices.
			data, err := json.Marshal(row)
			if err != nil {
				return Inbox{}, errProtocol
			}
			sum := sha256.Sum256(append(data, slot...))
			item.Revision = hex.EncodeToString(sum[:])
			result.Items = append(result.Items, item)
		}
	}
	return result, nil
}

func (c *Client) UpdateInbox(ctx context.Context, id, itemID, revision, action, text string) (Inbox, error) {
	before, err := c.SessionInbox(ctx, id)
	if err != nil {
		return Inbox{}, err
	}
	var item InboxItem
	for _, row := range before.Items {
		if row.ID == itemID && row.Revision == revision {
			item = row
			break
		}
	}
	if item.ID == "" {
		return Inbox{}, errors.New("session/inbox-changed")
	}
	if !item.Human {
		return Inbox{}, errors.New("session/inbox-readonly")
	}
	change := object{"kind": action}
	switch action {
	case "remove":
	case "steer":
		if item.Slot != "next-turn" {
			return Inbox{}, errors.New("session/steer-unavailable")
		}
	case "edit":
		if item.Attachments != 0 || strings.TrimSpace(text) == "" {
			return Inbox{}, errors.New("session/inbox-invalid-edit")
		}
		change["content"] = []object{{"type": "text", "text": text}}
	default:
		return Inbox{}, errors.New("session/inbox-readonly")
	}
	if ctx.Err() != nil {
		return Inbox{}, ctx.Err()
	}
	receipt, err := c.changeInbox(ctx, id, itemID, change)
	if remote, ok := errors.AsType[*RemoteError](err); ok {
		switch remote.Code {
		case "session/steer-unavailable", "session/queue-item-not-found":
			return Inbox{}, errors.New(remote.Code)
		}
	}
	if err != nil || obj(receipt)["accepted"] != true {
		return Inbox{}, errors.New("session/inbox-unconfirmed")
	}
	// The acknowledgement stands even if the read fails, or the agent has
	// already taken the edited/steered item and it no longer has a slot.
	after, err := c.SessionInbox(ctx, id)
	if err != nil || !after.Supported {
		return Inbox{Supported: true, ReadFailed: true}, nil
	}
	return after, nil
}
