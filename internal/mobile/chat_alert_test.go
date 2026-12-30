package mobile

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestChatAlertDelivery(t *testing.T) {
	var taps chatAlertTaps
	first := strings.Repeat("0a", 32)
	second := strings.Repeat("b4", 32)
	var opened []string
	open := func(key string) { opened = append(opened, key) }
	taps.click(first)
	taps.click(second)
	taps.listen(open)
	taps.listen(open)
	for _, key := range []string{"", "chat." + first, first[1:], second + "0", strings.ToUpper(first), strings.Repeat("g", 64)} {
		taps.click(key)
		if err := PostChatAlert(key, "approval", false); err == nil || err.Error() != "mobile/chat-alert-key" {
			t.Fatalf("accepted invalid route: %v", err)
		}
	}
	taps.click(first)
	if !slices.Equal(opened, []string{second, first}) {
		t.Fatal("unexpected startup or live notification taps")
	}
	taps.listen(nil)
	taps.click(first)
	taps.listen(func(key string) {
		taps.listen(nil)
		open(key)
	})
	taps.listen(open)
	if !slices.Equal(opened, []string{second, first, first}) {
		t.Fatal("re-registering delivered a claimed tap")
	}
}

func TestChatAlertCommandIsolation(t *testing.T) {
	for _, kind := range []string{"", "clear", "dismiss", "permission", "approval\x00", "done", "question:content"} {
		err := PostChatAlert(strings.Repeat("f", 64), kind, true)
		if err == nil || err.Error() != "mobile/chat-alert-kind" {
			t.Fatalf("notification crossed into another operation: %v", err)
		}
	}
}

func TestChatAlertAtStartup(t *testing.T) {
	for range 100 {
		var taps chatAlertTaps
		var sent atomic.Int32
		var workers sync.WaitGroup
		workers.Go(func() { taps.click(strings.Repeat("a", 64)) })
		workers.Go(func() { taps.listen(func(string) { sent.Add(1) }) })
		workers.Wait()
		if sent.Load() != 1 {
			t.Fatal("lost or duplicated notification tap")
		}
	}
}
