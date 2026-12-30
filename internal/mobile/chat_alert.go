package mobile

import (
	"errors"
	"strings"
	"sync"
)

func validChatAlertKey(key string) bool {
	return len(key) == 64 && strings.Trim(key, "0123456789abcdef") == ""
}

type AlertCommand func(action, key string, option bool) (string, error)

func PostChatAlert(key, kind string, silent bool) error {
	return AlertCommand(chatAlertCommand).Post(key, kind, silent)
}

// Only the opaque route and a closed set of labels may cross the notification boundary.
func (c AlertCommand) Post(key, kind string, silent bool) error {
	if !validChatAlertKey(key) {
		return errors.New("mobile/chat-alert-key")
	}
	switch kind {
	case "approval", "question", "completed", "stopped", "failed":
	default:
		return errors.New("mobile/chat-alert-kind")
	}
	state, err := c(kind, key, silent)
	if err != nil {
		return err
	}
	if state != "ok" {
		return errors.New("mobile/chat-alert-" + state)
	}
	return nil
}

func DismissChatAlert(key string) {
	AlertCommand(chatAlertCommand).Dismiss(key)
}

func (c AlertCommand) Dismiss(key string) {
	if validChatAlertKey(key) {
		_, _ = c("dismiss", key, false)
	}
}

func (c AlertCommand) Clear() { _, _ = c("clear", "", false) }

func ClearChatAlerts() { AlertCommand(chatAlertCommand).Clear() }

func ChatAlertPermission(request bool) (string, error) {
	return chatAlertCommand("permission", "", request)
}

// On a cold launch Android can deliver the tap before the service exists.
// Like launcher shortcuts, only the latest unclaimed navigation matters.
type chatAlertTaps struct {
	mu       sync.Mutex
	pending  string
	listener func(string)
}

func (s *chatAlertTaps) click(key string) {
	if !validChatAlertKey(key) {
		return
	}
	s.mu.Lock()
	listener := s.listener
	if listener == nil {
		s.pending = key
	}
	s.mu.Unlock()
	if listener != nil {
		listener(key)
	}
}

func (s *chatAlertTaps) listen(listener func(string)) {
	s.mu.Lock()
	s.listener = listener
	key := s.pending
	if listener != nil {
		s.pending = ""
	}
	s.mu.Unlock()
	if listener != nil && key != "" {
		listener(key)
	}
}
