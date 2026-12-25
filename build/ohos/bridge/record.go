//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Swkings/dsh-Go/internal/desktop"
)

func recordCommand(action, id string, seconds int) command {
	data, _ := json.Marshal(struct {
		ID      string `json:"id"`
		Seconds int    `json:"seconds"`
	}{id, seconds})
	value := string(data)
	return command{Action: "record." + action, Value: &value}
}

func (b *bridge) recorder(document context.Context) desktop.Recorder {
	if b.native == nil {
		return nil
	}
	return func(ctx context.Context, action, id string, seconds int) (int, string, error) {
		if action == "cancel" {
			ctx = document
		}
		raw, err := b.requestNative(ctx, recordCommand(action, id, seconds))
		if ctx.Err() != nil {
			// Cancelling the Wails call only retires its reply. An outstanding
			// permission request still owns the capture until ArkTS cancels it.
			if action != "cancel" && document.Err() == nil {
				_, _ = b.requestNative(document, recordCommand("cancel", id, 0))
			}
			return 0, "", ctx.Err()
		}
		var result struct {
			Error  string
			Length int
			Audio  string
		}
		if err != nil || json.Unmarshal([]byte(raw), &result) != nil {
			return 0, "", errors.New("speech/interrupted")
		}
		if result.Error != "" {
			return 0, "", errors.New(result.Error)
		}
		return result.Length, result.Audio, nil
	}
}
