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

func TestNativePanelsEngine(t *testing.T) {
	module := func(path string) string {
		t.Helper()
		file, err := filepath.Abs(filepath.Join("../..", path, "lib/index.js"))
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	patch := filepath.Join(t.TempDir(), "patch.json")
	body, err := json.Marshal([]object{
		{"id": "session-telemetry-otel", "disabled": true},
		{"id": "desktop-product-telemetry", "disabled": true},
		{"insert": []object{
			{"id": "dsh-go-bridge", "name": module("runtime/bridge/dsh-go-bridge")},
			{"id": "focus", "name": module("examples/plugins/dsh-go-example-styles")},
			{"id": "usage", "name": module("examples/plugins/dsh-go-example-usage"), "config": object{"ledgerPath": nil}},
		}},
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
	catalog, err := c.ReadNativePanels(ctx, "en")
	if err != nil || len(catalog.Items) != 2 {
		t.Fatal("usage panel unavailable", err)
	}
	p, focus := catalog.Items[0], catalog.Items[1]
	if focus.Package == "dsh-go-example-usage" {
		p, focus = focus, p
	}
	if p.Package != "dsh-go-example-usage" || p.Title != "Usage" || p.Revision == "" {
		t.Fatal("wrong contribution")
	}
	for range 2 {
		snapshot, err := c.ReadNativePanel(ctx, "en", p.Revision)
		if err != nil {
			t.Fatal("read usage snapshot", err)
		}
		view := snapshot.View
		lead := pluginBinding(view, "data.children[0].children[0]")
		values := list(pluginBinding(view, "data.children[1].series[0].values"))
		if obj(lead)["label"] != "Today" || obj(lead)["value"] != "0" || len(values) != 7 {
			t.Fatal("usage metric or chart did not resolve with the global scope")
		}
		encoded, _ := json.Marshal(snapshot.View)
		for _, field := range []string{"Copy summary", "actions", "data.today", "This chat"} {
			if strings.Contains(string(encoded), field) {
				t.Fatal("unsafe or unbound usage snapshot")
			}
		}
		action := snapshot.CopyAction
		if action == nil || action.Label != "Copy summary" || action.PanelID != "usage" || action.Version != "0.1.0" || action.Ticket == "" {
			t.Fatal("missing declared copy action")
		}
		result, err := c.InvokeNativePanelCopy(ctx, "en", p.Revision, action.Ticket)
		if err != nil || !strings.HasPrefix(result.Text, "Today: 0 tokens, Cache hits ") {
			t.Fatal("missing global usage preview", err)
		}
		if _, err := c.InvokeNativePanelCopy(ctx, "en", p.Revision, action.Ticket); err != errCopyStale {
			t.Fatal("reused confirmation")
		}
	}

	// The same installed usage plugin changes its first metric in a chat.
	id, err := c.Create(ctx, t.TempDir(), "")
	if err != nil {
		t.Fatal("create isolated chat")
	}
	tabs, err := c.ReadSessionPanels(ctx, id, "snapshot", "en")
	if err != nil || len(tabs.Items) != 2 {
		t.Fatal("session tabs unavailable", err)
	}
	item := tabs.Items[0]
	if item.Package != p.Package {
		item = tabs.Items[1]
	}
	if item.Package != p.Package || item.Revision == p.Revision {
		t.Fatal("missing session-specific usage selection")
	}
	tab, err := c.ReadSessionPanel(ctx, id, "snapshot", "en", item.Revision)
	if err != nil || tab.CopyAction != nil {
		t.Fatal("expected read-only session view", err)
	}
	metric := obj(pluginBinding(tab.View, "data.children[0].children[0]"))
	if metric["label"] != "This chat" || metric["value"] != "0" {
		t.Fatal("usage not bound to the empty session")
	}

	// This v2 panel has a second action which would open a web address.
	// The only exposed choice must remain the literal copy action.
	snapshot, err := c.ReadNativePanel(ctx, "en", focus.Revision)
	if err != nil || snapshot.CopyAction == nil || snapshot.CopyAction.PanelID != "focus" {
		t.Fatal("missing second plugin", err)
	}
	encoded, _ := json.Marshal(snapshot)
	if strings.Contains(string(encoded), "guide") {
		t.Fatal("unsupported action escaped")
	}
	type outcome struct {
		preview *NativeCopyPreview
		err     error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			preview, err := c.InvokeNativePanelCopy(ctx, "en", focus.Revision, snapshot.CopyAction.Ticket)
			results <- outcome{preview, err}
		}()
	}
	copied := 0
	for range 2 {
		result := <-results
		switch result.err {
		case nil:
			if result.preview.Text != "Weekly focus: 12.4 h · Completed: 7 / 10" {
				t.Fatal("wrong plugin result")
			}
			copied++
		case errCopyStale, errPluginsBusy:
		default:
			t.Fatal(result.err)
		}
	}
	if copied != 1 {
		t.Fatal("confirmation not consumed exactly once")
	}
}
