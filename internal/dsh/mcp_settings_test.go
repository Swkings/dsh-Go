package dsh

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func mcpSettingsView() object {
	return object{
		"ns": mcpNamespace, "revision": 0, "base": object{},
		"user": object{"servers": object{}}, "value": object{"servers": object{}},
	}
}

func describeMCP(view object, writable bool) object {
	return object{"ok": true, "value": object{"writable": writable, "namespaces": []object{view}}}
}

func mcpLayer(view object, layer string) object {
	return obj(obj(view[layer])["servers"])
}

func mcpHTTP(address string, enabled bool) object {
	return object{"transport": "streamable-http", "url": address, "enabled": enabled}
}

func TestMCPSettingsLifecycle(t *testing.T) {
	const name = "docs_1"
	const endpoint = "http://127.0.0.1:8080/private-path/"
	ctx := t.Context()
	view := mcpSettingsView()
	user, current := mcpLayer(view, "user"), mcpLayer(view, "value")
	path := []any{"servers", name}
	switchPath := []any{"servers", name, "enabled"}
	writes := []object{
		{"op": "set", "path": path, "value": mcpHTTP(endpoint, false)},
		{"op": "set", "path": switchPath, "value": true},
		{"op": "set", "path": switchPath, "value": false},
		{"op": "unset", "path": path},
	}
	count := 0
	c := profileClient(t, func(method string, args object) object {
		if method == "settings/describe" {
			return describeMCP(view, true)
		}
		if method != "settings/mutate" || count >= len(writes) || !reflect.DeepEqual(args, object{
			"ns": "mcp-manager", "expectedRevision": float64(count), "ops": []any{writes[count]},
		}) {
			t.Fatal("unexpected MCP request")
		}
		switch count {
		case 0:
			user[name] = mcpHTTP(endpoint, false)
			current[name] = object{
				"transport": "streamable-http", "url": endpoint, "enabled": false,
				"headers": object{}, "command": "", "args": []any{}, "env": object{}, "cwd": "",
				"startupTimeoutMs": 30000, "toolLoading": "eager",
			}
		case 1, 2:
			obj(user[name])["enabled"] = count == 1
			obj(current[name])["enabled"] = count == 1
		case 3:
			delete(user, name)
			delete(current, name)
		}
		count++
		view["revision"] = count
		return object{"ok": true, "value": view}
	})
	first, err := c.MCPSettings(ctx)
	if err != nil || !first.Writable || first.Revision != 0 || first.Servers == nil || len(first.Servers) != 0 {
		t.Fatal("missing settings", err)
	}
	added, err := c.CreateMCPServer(ctx, 0, name, endpoint)
	if err != nil || added.Revision != 1 || !reflect.DeepEqual(added.Servers, []MCPServer{{Name: name, Origin: "http://127.0.0.1:8080"}}) {
		t.Fatal("save did not return a disabled server with its origin only", err)
	}
	if _, err := c.SetMCPServerEnabled(ctx, 0, name, true); err != errMCPConflict {
		t.Fatal("stale switch", err)
	}
	if _, err := c.RemoveMCPServer(ctx, 0, name); err != errMCPConflict {
		t.Fatal("stale removal", err)
	}
	unchanged, err := c.SetMCPServerEnabled(ctx, 1, name, false)
	if err != nil || !reflect.DeepEqual(added, unchanged) || count != 1 {
		t.Fatal("redundant write", err)
	}
	on, err := c.SetMCPServerEnabled(ctx, 1, name, true)
	if err != nil || on.Revision != 2 || !on.Servers[0].Enabled {
		t.Fatal("enable", err)
	}
	off, err := c.SetMCPServerEnabled(ctx, 2, name, false)
	if err != nil || off.Revision != 3 || off.Servers[0].Enabled {
		t.Fatal("disable", err)
	}
	removed, err := c.RemoveMCPServer(ctx, 3, name)
	if err != nil || removed.Revision != 4 || len(removed.Servers) != 0 || count != len(writes) {
		t.Fatal("removal", err)
	}
}

func TestMCPSettingsFlutterDefaults(t *testing.T) {
	const name = "Docs"
	view := mcpSettingsView()
	for _, layer := range []string{"user", "value"} {
		mcpLayer(view, layer)[name] = object{
			"transport": "streamable-http", "url": "https://example.test/private", "enabled": true,
			"headers": object{}, "toolLoading": "eager", "reconnect": object{"enabled": true},
		}
	}
	c := profileClient(t, func(method string, args object) object {
		if method == "settings/describe" {
			return describeMCP(view, true)
		}
		want := object{"op": "set", "path": []any{"servers", name, "enabled"}, "value": false}
		if method != "settings/mutate" || !reflect.DeepEqual(args["ops"], []any{want}) {
			t.Fatal("replaced the Flutter settings instead of switching the server")
		}
		for _, layer := range []string{"user", "value"} {
			obj(mcpLayer(view, layer)[name])["enabled"] = false
		}
		view["revision"] = 1
		return object{"ok": true, "value": view}
	})
	off, err := c.SetMCPServerEnabled(t.Context(), 0, name, false)
	if err != nil || off.Revision != 1 || !reflect.DeepEqual(off.Servers, []MCPServer{{Name: name, Origin: "https://example.test"}}) {
		t.Fatal("could not switch a default Flutter HTTP server", err)
	}
}

func TestMCPSettingsNameOwnership(t *testing.T) {
	const endpoint = "https://example.test/mcp"
	view := mcpSettingsView()
	view["base"] = object{"servers": object{"Team_Docs": object{}}}
	view["secrets"] = []object{{"path": []string{"servers", "Other_Row", "headers"}}}
	for _, layer := range []string{"user", "value"} {
		mcpLayer(view, layer)["team-docs"] = mcpHTTP(endpoint, false)
	}
	writes := 0
	c := profileClient(t, func(method string, args object) object {
		if method == "settings/describe" {
			return describeMCP(view, true)
		}
		writes++
		if !reflect.DeepEqual(args["ops"], []any{object{"op": "unset", "path": []any{"servers", "team-docs"}}}) {
			t.Fatal("used a folded name as a mutation target")
		}
		for _, layer := range []string{"user", "value"} {
			delete(mcpLayer(view, layer), "team-docs")
		}
		view["revision"] = 1
		return object{"ok": true, "value": view}
	})
	after, err := c.RemoveMCPServer(t.Context(), 0, "team-docs")
	if err != nil || len(after.Servers) != 0 || writes != 1 {
		t.Fatal("an inherited alias was mistaken for the removed entry", err)
	}
	for _, name := range []string{"team-docs", "other-row"} {
		if _, err := c.CreateMCPServer(t.Context(), 1, name, endpoint); err != errMCPConflict {
			t.Fatal("an inherited or reserved name was not folded", err)
		}
	}
}

func TestMCPSettingsProtected(t *testing.T) {
	const id = "Team_Docs"
	const address = "https://private.example/hidden"
	for name, protect := range map[string]func(object){
		"inherited":         func(v object) { v["base"] = object{"servers": object{id: object{}}} },
		"no user":           func(v object) { delete(mcpLayer(v, "user"), id) },
		"not resolved":      func(v object) { delete(mcpLayer(v, "value"), id) },
		"different URL":     func(v object) { obj(mcpLayer(v, "value")[id])["url"] = address + "/other" },
		"different enabled": func(v object) { obj(mcpLayer(v, "value")[id])["enabled"] = true },
		"slot":              func(v object) { v["secrets"] = []object{{"path": []string{"servers", id, "headers"}}} },
		"headers":           func(v object) { obj(mcpLayer(v, "value")[id])["headers"] = object{"Authorization": "private"} },
		"oauth":             func(v object) { obj(mcpLayer(v, "user")[id])["oauth"] = object{"credentialKey": "private"} },
		"nondefault":        func(v object) { obj(mcpLayer(v, "value")[id])["toolLoading"] = "on-demand" },
		"reconnect off":     func(v object) { obj(mcpLayer(v, "user")[id])["reconnect"] = object{"enabled": false} },
		"reconnect type":    func(v object) { obj(mcpLayer(v, "user")[id])["reconnect"] = object{"enabled": "true"} },
		"reconnect empty":   func(v object) { obj(mcpLayer(v, "value")[id])["reconnect"] = object{} },
		"unknown":           func(v object) { obj(mcpLayer(v, "user")[id])["extension"] = "private" },
		"command":           func(v object) { obj(mcpLayer(v, "value")[id])["command"] = "private" },
		"reconnect extra": func(v object) {
			obj(mcpLayer(v, "value")[id])["reconnect"] = object{"enabled": true, "maxAttempts": 3}
		},
		"stdio": func(v object) {
			for _, layer := range []string{"user", "value"} {
				mcpLayer(v, layer)[id] = object{"transport": "stdio", "command": "private"}
			}
		},
		"template": func(v object) {
			for _, layer := range []string{"user", "value"} {
				mcpLayer(v, layer)[id] = mcpHTTP(address+"/${credential:PRIVATE}", false)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			view := mcpSettingsView()
			mcpLayer(view, "user")[id], mcpLayer(view, "value")[id] = mcpHTTP(address, false), mcpHTTP(address, false)
			protect(view)
			c := profileClient(t, func(method string, args object) object {
				if method != "settings/describe" {
					t.Fatal("modified a protected entry")
				}
				return describeMCP(view, true)
			})
			ctx := t.Context()
			list, err := c.MCPSettings(ctx)
			if err != nil || len(list.Servers) != 0 {
				t.Fatal("claimed private entry", err)
			}
			raw, _ := json.Marshal(list)
			if strings.Contains(string(raw), "private") {
				t.Fatal("escaped private settings")
			}
			if _, err := c.CreateMCPServer(ctx, 0, "team-docs", "https://public.example"); err != errMCPConflict {
				t.Fatal("shadowed private entry", err)
			}
			if _, err := c.SetMCPServerEnabled(ctx, 0, id, true); err != errMCPConflict {
				t.Fatal("activated protected entry", err)
			}
			if _, err := c.RemoveMCPServer(ctx, 0, id); err != errMCPConflict {
				t.Fatal("removed protected entry", err)
			}
		})
	}
}
