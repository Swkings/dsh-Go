//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
)

type command struct {
	ID     string  `json:"id"`
	Action string  `json:"action"`
	Value  *string `json:"value,omitempty"`
}

func (b *bridge) engine(ctx context.Context, action string) (string, error) {
	switch action {
	case "status", "install", "start", "stop", "credentials", "background", "background-enable", "background-disable":
	default:
		return "", errors.New("mobile/invalid-action")
	}
	return b.requestNative(ctx, command{Action: action})
}

func (b *bridge) requestNative(ctx context.Context, cmd command) (string, error) {
	id := uuid.NewString()
	cmd.ID = id
	raw, _ := json.Marshal(cmd)
	reply := make(chan string, 1)
	b.mu.Lock()
	if b.native == nil || ctx.Err() != nil {
		b.mu.Unlock()
		return "", context.Canceled
	}
	b.receipts[id] = reply
	b.native(raw)
	b.mu.Unlock()
	select {
	case state := <-reply:
		return state, nil
	case <-ctx.Done():
		b.mu.Lock()
		// complete already promised the native side that Go accepted this
		// result. A concurrent timeout cannot revoke that acknowledgement.
		if b.receipts[id] == nil {
			b.mu.Unlock()
			return <-reply, nil
		}
		delete(b.receipts, id)
		b.mu.Unlock()
		return "", ctx.Err()
	}
}

// Only the private N-API callback can complete a command. ArkWeb's send
// uses a different dispatch table even when given the same request ID.
func (b *bridge) complete(raw []byte) bool {
	var result struct {
		ID    string          `json:"id"`
		State json.RawMessage `json:"state"`
		Tap   *alertRoute     `json:"chatAlertClick"`
		Probe string          `json:"chatAlertPending"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if result.Probe != "" {
		// A notification queued behind another system call can outlive the
		// request. The private preflight must not consume its receipt.
		return result.ID == "" && result.State == nil && result.Tap == nil &&
			b.alerts != nil && b.alerts.document.Err() == nil && b.receipts[result.Probe] != nil
	}
	if result.Tap != nil {
		return result.ID == "" && result.State == nil && b.alerts.enqueue(*result.Tap)
	}
	if result.State == nil {
		return false
	}
	reply := b.receipts[result.ID]
	if reply == nil || b.native == nil {
		return false
	}
	delete(b.receipts, result.ID)
	reply <- string(result.State)
	return true
}
