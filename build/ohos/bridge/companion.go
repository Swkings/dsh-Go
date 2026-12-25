//go:build server && ohos

package main

import (
	"context"
	"encoding/json"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

func (b *bridge) companionWidget(ctx context.Context, args []json.RawMessage, value any) string {
	var op string
	if len(args) != 2 || json.Unmarshal(args[0], &op) != nil || op != "state" || string(args[1]) != "null" {
		return ""
	}
	snapshot := value.(map[string]any)
	delete(snapshot, "widgetError")
	if b.receipts == nil {
		return ""
	}
	current := func() bool {
		connection, err := b.service.PromptConnection()
		return ctx.Err() == nil && err == nil && snapshot["connection"] == connection
	}
	if !current() {
		return "companion/store-changed"
	}
	data, _ := json.Marshal(mobile.CompanionActivity(snapshot))
	payload := string(data)
	raw, err := b.requestNative(ctx, command{Action: "widget.update", Value: &payload})
	if !current() {
		return "companion/store-changed"
	}
	var state string
	if err != nil || json.Unmarshal([]byte(raw), &state) != nil || state != "saved" {
		snapshot["widgetError"] = "companion/widget-failed"
	}
	return ""
}
