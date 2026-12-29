package desktop

import (
	"context"
	"testing"
	"time"
)

func TestSessionSkillConnection(t *testing.T) {
	s, _ := commandHost(t, func(context.Context, string, commandObject) commandObject {
		t.Error("stale catalog reached another Host")
		return nil
	})
	frame := make(chan map[string]any, 1)
	s.emit = func(key string, v any) {
		if key == "tool:test" {
			frame <- v.(map[string]any)
		}
	}
	if err := s.Subscribe("test", "skills", map[string]any{"connection": "retired", "sessionId": "shared"}); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-frame:
		if result["done"] != true || result["error"] != "dsh/disconnected" {
			t.Fatal("missing disconnect")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing stream completion")
	}
}
