package dsh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestCordisEngine(t *testing.T) {
	fixture, err := filepath.Abs("testdata/cordis.mjs")
	if err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(t.TempDir(), "cordis.json")
	body, err := json.Marshal([]object{
		{"id": "session-title-llm", "disabled": true},
		{"id": "session-telemetry-otel", "disabled": true},
		{"id": "desktop-product-telemetry", "disabled": true},
		{"insert": []object{{"id": "interop-cordis", "name": fixture}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(patch, body, 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal("isolated login failed")
	}
	defer c.Close()
	initial, err := c.CordisInventory(ctx)
	if err != nil || len(initial.Plugins) != 0 {
		t.Fatal("expected empty dynamic inventory", err)
	}
	changes := make(chan struct{}, 8)
	done := make(chan error, 1)
	go func() { done <- c.WatchCordis(ctx, func() { changes <- struct{}{} }) }()
	changed := func(why string) {
		t.Helper()
		select {
		case <-changes:
		case err := <-done:
			t.Fatalf("observer closed before %s: %v", why, err)
		case <-time.After(5 * time.Second):
			t.Fatal("missing Cordis invalidation", why)
		}
	}
	changed("initial snapshot")
	id, err := c.Create(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal("session creation failed")
	}
	changed("activation")
	panel, err := c.CordisInventory(ctx)
	if err != nil || len(panel.Plugins) != 1 {
		t.Fatal("missing inventory", err)
	}
	p := panel.Plugins[0]
	if p.AgentID != id || p.Name != "Clock" || p.Status != "running" || !p.Host || p.Client || p.Versions != 2 || p.Revision == "" {
		t.Fatal("wrong running version")
	}
	stopped, err := c.StopCordisPlugin(ctx, p.Revision)
	if err != nil || stopped.Outcome != "stopped" || len(stopped.Plugins) != 1 || stopped.Plugins[0].Running || stopped.Plugins[0].Versions != 2 {
		t.Fatal("stop did not retain both definitions", err)
	}
	changed("retraction")
	if _, err := c.RemoveCordisPlugin(ctx, p.Revision); err != errCordisStale {
		t.Fatal("used outdated confirmation", err)
	}
	removed, err := c.RemoveCordisPlugin(ctx, stopped.Plugins[0].Revision)
	if err != nil || removed.Outcome != "removed" || len(removed.Plugins) != 0 {
		t.Fatal("definitions remain after removal", err)
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatal("Cordis watcher did not detach", err)
	}
}
