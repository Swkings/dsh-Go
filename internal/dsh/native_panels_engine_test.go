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
	if err != nil || len(catalog.Items) != 1 {
		t.Fatal("usage panel unavailable", err)
	}
	p := catalog.Items[0]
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
		encoded, _ := json.Marshal(snapshot)
		for _, field := range []string{"Copy summary", "actions", "data.today", "This chat"} {
			if strings.Contains(string(encoded), field) {
				t.Fatal("unsafe or unbound usage snapshot")
			}
		}
	}
}
