package desktop

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestMCPServerEngine(t *testing.T) {
	fixture := &testengine.MCPServer{T: t}
	server := httptest.NewServer(fixture)
	defer server.Close()
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	s := New(nil)
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("isolated login failed")
	}
	c, generation, err := s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	const name = "Harbor"
	initial, err := s.MCPSettings(ctx, generation)
	if err != nil || !initial.Writable || len(initial.Servers) != 0 {
		t.Fatal("expected empty editable server list", err)
	}
	created, err := s.CreateMCPServer(ctx, generation, initial.Revision, name, server.URL+"/mcp")
	if err != nil || len(created.Servers) != 1 || created.Servers[0].Enabled || created.Servers[0].Origin != server.URL {
		t.Fatal("unconfirmed disabled server", err)
	}
	wait := func(state string, minimum int32) {
		t.Helper()
		watch, stop := context.WithCancel(ctx)
		defer stop()
		seen := false
		err := c.WatchMCP(watch, func(data any) {
			for _, item := range data.([]map[string]any) {
				if item["name"] != name || item["configured"] != true {
					continue
				}
				status := item["status"].(map[string]any)
				if status["state"] == state && fixture.Listings.Load() >= minimum && (state != "connected" || status["toolCount"] == int64(1)) {
					seen = true
					stop()
				}
			}
		})
		if !seen {
			t.Fatal("missing MCP state", state, err)
		}
	}
	wait("disabled", 0)
	if fixture.Requests.Load() != 0 {
		t.Fatal("creating a disabled route contacted the server")
	}
	if _, err = s.ProbeMCPServer(ctx, "retired", name); !errors.Is(err, errDisconnected) {
		t.Fatal("probe not bound to the form")
	}
	if _, err = s.Tool(ctx, "mcpManager/probe", map[string]any{"name": name}); err == nil {
		t.Fatal("unscoped probe was accepted")
	}
	probe, err := s.ProbeMCPServer(ctx, generation, name)
	if err != nil || !probe.OK || !slices.Equal(probe.ToolNames, []string{"harbor"}) || !probe.CloseConfirmed || probe.CleanupFailed {
		t.Fatal("failed to probe and close", err, probe.Stage, probe.CloseConfirmed, probe.CleanupFailed)
	}
	if _, err = s.SetMCPServerEnabled(ctx, generation, initial.Revision, name, true); err == nil || err.Error() != "mcp/conflict" {
		t.Fatal("stale edit did not conflict", err)
	}
	enabled, err := s.SetMCPServerEnabled(ctx, generation, created.Revision, name, true)
	if err != nil || len(enabled.Servers) != 1 || !enabled.Servers[0].Enabled {
		t.Fatal("missing enabled setting", err)
	}
	wait("connected", 2)
	before := fixture.Listings.Load()
	if err = s.RestartMCPServer(ctx, generation, name); err != nil {
		t.Fatal(err)
	}
	wait("connected", before+1)
	disabled, err := s.SetMCPServerEnabled(ctx, generation, enabled.Revision, name, false)
	if err != nil || len(disabled.Servers) != 1 || disabled.Servers[0].Enabled {
		t.Fatal("missing disabled setting", err)
	}
	wait("disabled", 0)
	removed, err := s.RemoveMCPServer(ctx, generation, disabled.Revision, name)
	if err != nil || len(removed.Servers) != 0 {
		t.Fatal("removal not confirmed", err)
	}

	// McpHostServerFormPage submits these fields even with no advanced edits.
	type dict = map[string]any
	entry := dict{
		"transport": "streamable-http", "url": server.URL + "/mcp", "enabled": true,
		"headers": dict{}, "toolLoading": "eager", "reconnect": dict{"enabled": true},
	}
	before = fixture.Listings.Load()
	_, err = c.Call(ctx, "settings/mutate", dict{
		"ns": "mcp-manager", "expectedRevision": removed.Revision,
		"ops": []dict{{"op": "set", "path": []string{"servers", name}, "value": entry}},
	})
	if err != nil {
		t.Fatal("Host rejected the Flutter defaults", err)
	}
	wait("connected", before+1)
	imported, err := s.MCPSettings(ctx, generation)
	if err != nil || len(imported.Servers) != 1 || !imported.Servers[0].Enabled || imported.Servers[0].Origin != server.URL {
		t.Fatal("Flutter service missing from settings", err)
	}
	if _, err := s.SetMCPServerEnabled(ctx, generation, imported.Revision, name, false); err != nil {
		t.Fatal("could not disable Flutter service", err)
	}
	wait("disabled", 0)
	views, err := c.Call(ctx, "settings/describe", nil)
	if err != nil {
		t.Fatal(err)
	}
	var saved any
	for _, raw := range views.(dict)["namespaces"].([]any) {
		if view := raw.(dict); view["ns"] == "mcp-manager" {
			saved = view["user"].(dict)["servers"].(dict)[name]
		}
	}
	entry["enabled"] = false
	if !reflect.DeepEqual(saved, entry) {
		t.Fatal("switching the service changed other Flutter settings")
	}
}
