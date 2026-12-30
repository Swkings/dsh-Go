package mobile

import (
	"strings"
	"testing"
)

func TestChatActivityBoundary(t *testing.T) {
	key := strings.Repeat("f", 64)
	calls := 0
	c := AlertCommand(func(op, route string, option bool) (string, error) {
		calls++
		if option || (op == "live.clear" && route != "") || (op != "live.clear" && !strings.HasPrefix(route, key)) {
			t.Fatal("invalid activity route")
		}
		return "ok", nil
	})
	for _, kind := range []string{"running", "approval", "question", ""} {
		if err := c.Activity(ChatActivity{Key: key, Kind: kind}); err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []ChatActivity{{Key: "private", Kind: "approval"}, {Key: key, Kind: "approve"}, {Key: key, Kind: "permission"}} {
		if c.Activity(state) == nil {
			t.Fatal("accepted arbitrary activity command")
		}
	}
	if calls != 4 {
		t.Fatal(calls)
	}
}
