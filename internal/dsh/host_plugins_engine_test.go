package dsh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestHostPluginsEngine(t *testing.T) {
	// A launch overlay has priority over the profile. Only this temporary
	// no-op entry is targeted; no registry, install, account or model.
	dir := t.TempDir()
	module := filepath.Join(dir, "plugin.mjs")
	if err := os.WriteFile(module, []byte("export function apply() {}"), 0600); err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(dir, "patch.json")
	body, err := json.Marshal([]object{
		{"id": "session-telemetry-otel", "disabled": true},
		{"id": "desktop-product-telemetry", "disabled": true},
		{"insert": []object{{"id": "test-plugin-switch", "name": module, "disabled": false}}},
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
	changes := make(chan struct{}, 4)
	done := make(chan error, 1)
	go func() { done <- c.WatchHostPlugins(ctx, func() { changes <- struct{}{} }) }()
	changed := func() {
		t.Helper()
		select {
		case <-changes:
		case err := <-done:
			t.Fatal("plugin observer", err)
		case <-time.After(5 * time.Second):
			t.Fatal("missing inventory invalidation")
		}
	}
	changed()
	if catalog, err := c.ReadHostPlugins(ctx, true); err != nil || len(catalog.Items) == 0 {
		t.Fatal("bundle list", err)
	}
	inventory, err := c.ReadHostPlugins(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	find := func(list *HostPlugins) HostPlugin {
		t.Helper()
		for _, p := range list.Items {
			if strings.HasSuffix(p.ID, "test-plugin-switch") {
				return p
			}
		}
		t.Fatal("missing synthetic plugin")
		return HostPlugin{}
	}
	p := find(inventory)
	if !p.Enabled || p.Revision == "" {
		t.Fatal("unexpected loader configuration", p.ReadOnlyReason)
	}
	after, err := c.SetHostPlugin(ctx, false, p.Revision, false)
	if err != nil {
		t.Fatal("plugin toggle", err)
	}
	changed()
	if after.Application != "overridden" || !find(after).Enabled {
		t.Fatal("launch overlay ignored", after.Application)
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatal("watch did not detach", err)
	}
}

func TestHostPluginsSpeechBundle(t *testing.T) {
	base, token := testengine.Start(t)
	ctx := t.Context()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	const name = "@deepseek-ai/dsh-experimental-voice-input-bundle"
	current := func() HostPlugin {
		t.Helper()
		catalog, err := c.ReadHostPlugins(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range catalog.Items {
			if p.ID == name {
				return p
			}
		}
		t.Fatal("missing bundled speech fixture")
		return HostPlugin{}
	}
	before := current()
	if before.Enabled || before.Revision == "" {
		t.Fatal("unexpected initial speech plugin state", before.Enabled, before.Installed, before.ReadOnlyReason)
	}
	result, err := c.SetHostPlugin(ctx, true, before.Revision, true)
	after := current()
	if err != nil || result.Application != "applied" || !after.Enabled {
		t.Error("unverified speech bundle change", err, before.Installed, after.Installed, after.Enabled, before.identity == after.identity)
	}
}
