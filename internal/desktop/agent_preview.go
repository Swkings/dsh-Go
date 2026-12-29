package desktop

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/host"
	"github.com/Swkings/dsh-Go/internal/privacy"
)

func agentPreview(ctx context.Context, ch *host.Channel, args map[string]any) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	page, err := ch.Call(ctx, "preview", args)
	if err != nil {
		return nil, err
	}
	return savedAgentMessages(page)
}

var previewNotes = regexp.MustCompile(`(?is)<dsh-note>.*?(?:</dsh-note>|$)|<think>.*?(?:</think>|$)`)

// A saved transcript has no live instance. Never pass request handles,
// attachments, reasoning, tool arguments or command output to the webview.
func savedAgentMessages(page map[string]any) (map[string]any, error) {
	events, ok := page["events"].([]any)
	if !ok { // The host returns null for a missing or unreadable file.
		return nil, errors.New("agent-preview-unreadable")
	}
	earlier, _ := page["hasEarlier"].(bool)
	messages := make([]map[string]string, 0)
	omitted := false
	for _, raw := range events {
		event, _ := raw.(map[string]any)
		var role, text string
		switch event["type"] {
		case "user.message":
			if source := event["source"]; source != nil && source != "user" {
				omitted = true
				continue
			}
			role = "user"
			text, _ = event["text"].(string)
		case "assistant.message":
			role = "assistant"
			if blocks, ok := event["blocks"].([]any); ok {
				var visible strings.Builder
				for _, rawBlock := range blocks {
					block, _ := rawBlock.(map[string]any)
					if block["type"] == "text" {
						part, _ := block["text"].(string)
						visible.WriteString(part)
					}
				}
				text = visible.String()
			} else {
				text, _ = event["text"].(string)
			}
		case "tool.call":
			role = "tool"
			text, _ = event["name"].(string)
			if privacy.UnsafeLabel(text) {
				text = ""
			}
		case "permission.request", "question.request":
			messages = append(messages, map[string]string{"role": "request"})
			continue
		default:
			continue
		}
		text = previewNotes.ReplaceAllString(text, "")
		if strings.TrimSpace(text) == "" || privacy.Sensitive(text) {
			omitted = true
			continue
		}
		messages = append(messages, map[string]string{"role": role, "text": text})
	}
	return map[string]any{"messages": messages, "hasEarlier": earlier, "omitted": omitted}, nil
}
