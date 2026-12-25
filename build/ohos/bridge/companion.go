//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
)

type widgetState struct {
	Activity    string `json:"activity"`
	RemainingMS int64  `json:"remainingMs"`
}

// Host and device clocks need not agree. No Host timestamps, account or
// memory fields are part of the widget protocol.
func companionActivity(snapshot map[string]any) widgetState {
	state, _ := snapshot["state"].(map[string]any)
	activity, _ := state["activity"].(string)
	switch activity {
	case "snack", "play", "rest":
		at, ok := snapshot["asOf"].(float64)
		until, valid := state["activityUntil"].(float64)
		if ok && valid && at >= 0 && until > at && until < 1<<53 &&
			at == float64(int64(at)) && until == float64(int64(until)) {
			return widgetState{activity, int64(until - at)}
		}
	}
	return widgetState{Activity: "idle"}
}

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
	data, _ := json.Marshal(companionActivity(snapshot))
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
