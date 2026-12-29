package desktop

import (
	"context"
	"sync/atomic"
	"testing"
)

func TestHostPluginsConnection(t *testing.T) {
	type obj = commandObject
	var writes atomic.Int32
	s, _ := commandHost(t, func(_ context.Context, method string, args obj) obj {
		switch method {
		case "pluginManager/listBundles":
			return obj{"ok": true, "value": []obj{{"name": "optional", "optional": true, "enabled": writes.Load() != 0}}}
		case "pluginManager/setBundleEnabled":
			writes.Add(1)
			if args["name"] != "optional" || args["enabled"] != true {
				t.Error("wrong target")
			}
			return obj{"ok": true, "value": obj{"stage": "enable", "target": "optional", "enabled": true, "application": "applied"}}
		default:
			t.Error("unexpected host method")
			return nil
		}
	})
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	panel, err := s.ReadHostPlugins(ctx, connection, true)
	if err != nil || len(panel.Items) != 1 {
		t.Fatal("inventory", err)
	}
	revision := panel.Items[0].Revision
	for _, verb := range []string{"setBundleEnabled", "setPluginEnabled", "inspect", "listVersions", "installBundle", "removeBundle", "updateBundle"} {
		if _, err = s.Tool(ctx, "pluginManager/"+verb, nil); err == nil || err.Error() != "dsh/unsupported-operation" {
			t.Fatal("unscoped plugin operation allowed", verb)
		}
	}
	if _, err = s.ReadHostPlugins(ctx, "stale", true); err != errDisconnected {
		t.Fatal("stale read", err)
	}
	if _, err = s.SetHostPlugin(ctx, "stale", true, revision, true); err != errDisconnected {
		t.Fatal("stale write", err)
	}
	panel, err = s.SetHostPlugin(ctx, connection, true, revision, true)
	if err != nil || panel.Application != "applied" || !panel.Items[0].Enabled || writes.Load() != 1 {
		t.Fatal("unconfirmed readback", err)
	}
}
