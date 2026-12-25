package dsh

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

type TeamMessage struct {
	SenderID    string `json:"senderId"`
	SenderName  string `json:"senderName"`
	RecipientID string `json:"recipientId"`
	Text        string `json:"text"`
	Time        int64  `json:"time"`
}

type TeamInbox struct {
	Messages   []TeamMessage `json:"messages"`
	Unreadable []string      `json:"unreadable"`
}

var teamPrefix = regexp.MustCompile(`^Team message from (.+?):\s*$`)

func teamMessage(recipient string, event object) *TeamMessage {
	if event["type"] != "user/message" {
		return nil
	}
	data := obj(event["data"])
	source := obj(data["source"])
	if source["kind"] != "agent-message" && source["kind"] != "team-message" {
		return nil
	}
	var parts []string
	for _, item := range list(data["content"]) {
		part := obj(item)
		if part["type"] == "text" {
			parts = append(parts, str(part["text"]))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	name := str(source["senderName"])
	if match := teamPrefix.FindStringSubmatch(strings.TrimSpace(parts[0])); match != nil {
		name = cmp.Or(name, match[1])
		parts = parts[1:]
	} else if source["kind"] == "agent-message" && name == "" {
		return nil
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" {
		return nil
	}
	at, _ := integer(event["time"])
	return &TeamMessage{SenderID: cmp.Or(str(source["senderSessionId"]), str(source["senderId"])),
		SenderName: name, RecipientID: recipient, Text: text, Time: at}
}

func (c *Client) memberInbox(ctx context.Context, id string) ([]TeamMessage, bool) {
	var messages []TeamMessage
	request := object{"address": c.address(id), "maxMessages": 200}
	complete := errors.New("snapshot received")
	err := c.stream(ctx, "session/follow", object{"request": request}, nil, "", func(item delivery) error {
		frame := obj(item.item)
		rows, ok := frame["records"].([]any)
		if frame["type"] != "snapshot" || !ok {
			return errProtocol
		}
		for _, row := range rows {
			if message := teamMessage(id, obj(obj(row)["event"])); message != nil {
				messages = append(messages, *message)
			}
		}
		return complete
	})
	return messages, errors.Is(err, complete)
}

// Only each recipient's inbox carries its copy. An unreadable log is not an
// empty inbox, and a short follow must never cancel a running member's turn.
func (c *Client) TeamInbox(ctx context.Context, root string) (TeamInbox, error) {
	board, err := c.TeamBoard(ctx, root)
	if err != nil {
		return TeamInbox{}, err
	}
	if board == nil {
		return TeamInbox{}, errors.New("agentTeams/unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	var mu sync.Mutex
	var inbox TeamInbox
	for _, member := range board.Members {
		wg.Go(func() {
			rows, ok := c.memberInbox(ctx, member.ID)
			mu.Lock()
			defer mu.Unlock()
			if ok {
				inbox.Messages = append(inbox.Messages, rows...)
			} else {
				inbox.Unreadable = append(inbox.Unreadable, member.ID)
			}
		})
	}
	wg.Wait()
	slices.SortFunc(inbox.Messages, func(a, b TeamMessage) int { return cmp.Compare(b.Time, a.Time) })
	return inbox, nil
}
