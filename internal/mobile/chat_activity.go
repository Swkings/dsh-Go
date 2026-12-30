package mobile

import (
	"errors"
	"runtime"
	"strconv"
)

// Only public progress and an opaque navigation target leave the Go client.
type ChatActivity struct {
	Kind  string
	Key   string
	Since int64
	Extra int
}

func UpdateChatActivity(state ChatActivity) error {
	return AlertCommand(chatAlertCommand).Activity(state)
}

func ChatActivityStatus() (string, error) {
	return chatAlertCommand("live.status", "", false)
}

func (c AlertCommand) Activity(state ChatActivity) error {
	action := state.Kind
	key := state.Key
	switch action {
	case "":
		action = "clear"
		key = ""
	case "running", "approval", "question":
		if !validChatAlertKey(key) {
			return errors.New("mobile/chat-alert-key")
		}
		// The Android chronometer and badge are native. Keep the route itself
		// unchanged on other platforms and never pass a conversation title.
		if runtime.GOOS == "android" {
			key += ":" + strconv.FormatInt(state.Since, 10) + ":" + strconv.Itoa(state.Extra)
		}
	default:
		return errors.New("mobile/chat-alert-kind")
	}
	status, err := c("live."+action, key, false)
	if err != nil {
		return err
	}
	switch status {
	case "ok", "denied", "disabled", "unsupported", "pending":
		return nil
	}
	return errors.New("mobile/chat-activity-failed")
}
