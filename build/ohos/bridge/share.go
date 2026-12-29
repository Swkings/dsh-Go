//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf16"

	"github.com/Swkings/dsh-Go/internal/desktop"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/google/uuid"
)

func textTicket(id string) bool {
	s, ok := strings.CutPrefix(id, "text:")
	return ok && len(s) == 36 && uuid.Validate(s) == nil
}

// The ArkWeb document is the lifetime of the inbox. Resolve only its text
// tickets through the private N-API channel, never desktop files or profiles.
func (b *bridge) textShare(ctx context.Context, args []json.RawMessage) (any, string) {
	cmd := command{Action: "share.pending"}
	var ticket, owner string
	if len(args) != 0 {
		if json.Unmarshal(args[0], &ticket) != nil || !textTicket(ticket) {
			return nil, "share/stale"
		}
		cmd.Value = &ticket
		switch string(args[1]) {
		case "false":
			cmd.Action = "share.cancel"
		case "true":
			var err error
			owner, err = b.service.PromptConnection()
			if err != nil {
				return nil, "dsh/disconnected"
			}
			cmd.Action = "share.preview"
		default:
			return nil, "ohos/invalid-arguments"
		}
	} else if b.receipts == nil {
		return "", ""
	}

	raw, err := b.requestNative(ctx, cmd)
	var state struct {
		ID, Error, Text, Title string
	}
	if err != nil || json.Unmarshal([]byte(raw), &state) != nil {
		return nil, "share/read"
	}
	if cmd.Action == "share.pending" {
		if state.ID != "" && !textTicket(state.ID) {
			return nil, "share/read"
		}
		return state.ID, ""
	}
	if state.ID != ticket {
		return nil, "share/stale"
	}
	if cmd.Action == "share.cancel" {
		return nil, ""
	}
	if current, err := b.service.PromptConnection(); err != nil || owner != current {
		return nil, "dsh/disconnected"
	}
	if state.Error == "share/too-large" {
		return nil, state.Error
	}
	if state.Error != "" {
		return nil, "share/read"
	}
	text := mobile.ComposeSharedText(state.Text, state.Title)
	if len(utf16.Encode([]rune(text))) > 200000 {
		return nil, "share/too-large"
	}
	if err := mobile.ValidateSharedText(text); err != nil {
		return nil, err.Error()
	}
	return &desktop.OpenedShare{Text: text}, ""
}
