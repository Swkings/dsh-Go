//go:build (!android && !ios) || !cgo

package mobile

import (
	"strings"
	"testing"
)

func TestChatAlertUnsupported(t *testing.T) {
	for _, request := range []bool{false, true} {
		if state, err := ChatAlertPermission(request); err != nil || state != "unsupported" {
			t.Fatalf("unsupported platform: %q %v", state, err)
		}
	}
	key := strings.Repeat("a", 64)
	for _, kind := range []string{"approval", "question", "completed", "stopped", "failed"} {
		if err := PostChatAlert(key, kind, false); err == nil || err.Error() != "mobile/chat-alert-unsupported" {
			t.Fatalf("unexpected unsupported result: %v", err)
		}
	}
	OnChatAlertClick(func(string) { t.Error("unexpected click") })
	DismissChatAlert(key)
	ClearChatAlerts()
}
