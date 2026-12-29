package desktop

import (
	"context"
	"testing"
)

func TestAgentPresetGeneration(t *testing.T) {
	s, _ := commandHost(t, func(context.Context, string, commandObject) commandObject {
		t.Error("stale preset request reached another host")
		return nil
	})
	ctx := t.Context()
	if _, err := s.ReadAgentPresets(ctx, "retired"); err != errDisconnected {
		t.Fatal(err)
	}
	if _, err := s.ReadAgentPreset(ctx, "retired", "standard"); err != errDisconnected {
		t.Fatal(err)
	}
	if _, err := s.SetDefaultAgentPreset(ctx, "retired", 0, "chat", false); err != errDisconnected {
		t.Fatal(err)
	}
}
