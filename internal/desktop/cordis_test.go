package desktop

import (
	"context"
	"sync/atomic"
	"testing"
)

func TestCordisConnection(t *testing.T) {
	type obj = commandObject
	var calls atomic.Int32
	s, _ := commandHost(t, func(_ context.Context, method string, args obj) obj {
		calls.Add(1)
		if method != "dynamicCordisRunner/inventory" {
			t.Error("unexpected mutation")
		}
		return obj{"ok": true, "value": []obj{{"pluginId": "clock", "agentId": "agent", "packages": []obj{{"packageId": "v1"}}}}}
	})
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	panel, err := s.CordisInventory(ctx, connection)
	if err != nil || len(panel.Plugins) != 1 {
		t.Fatal("inventory", err)
	}
	revision := panel.Plugins[0].Revision
	if _, err = s.CordisInventory(ctx, "stale"); err != errDisconnected {
		t.Fatal("stale read", err)
	}
	if _, err = s.StopCordisPlugin(ctx, "stale", revision); err != errDisconnected {
		t.Fatal("stale stop", err)
	}
	if _, err = s.RemoveCordisPlugin(ctx, "stale", revision); err != errDisconnected {
		t.Fatal("stale removal", err)
	}
	for _, verb := range []string{"inventory", "stopFromPanel", "undefineFromPanel", "run", "define"} {
		if _, err = s.Tool(ctx, "dynamicCordisRunner/"+verb, nil); err == nil || err.Error() != "dsh/unsupported-operation" {
			t.Fatal("generic Cordis dispatch allowed")
		}
	}
	if calls.Load() != 1 {
		t.Fatal("stale or unsupported dispatch")
	}
}
