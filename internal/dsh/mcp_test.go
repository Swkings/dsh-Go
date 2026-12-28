package dsh

import (
	"strings"
	"testing"
)

func TestMCPSettingsInvalidDraft(t *testing.T) {
	c := profileClient(t, func(string, object) object {
		t.Fatal("invalid MCP draft reached the Host")
		return nil
	})
	for _, name := range []string{"", "a.b", "name/path", "two words", "__proto__", strings.Repeat("a", 33)} {
		if _, err := c.CreateMCPServer(t.Context(), 0, name, "https://host/mcp"); err != errMCPInvalid {
			t.Fatal("invalid server name")
		}
	}
	for _, address := range []string{
		"", "file:///tmp/script", "https:///mcp", "http://host:99999", "https://host/a b", "http://host\\mcp",
		"https://user@host", "https://host/?query", "https://host/#fragment", "https://host/%0D",
		"https://host/${credential:PRIVATE}", "https://host/%24%7Bcredential%3APRIVATE%7D",
	} {
		if _, err := c.CreateMCPServer(t.Context(), 0, "docs", address); err != errMCPInvalid {
			t.Fatal("unsafe MCP destination")
		}
	}
}

func TestMCPSettingsAuthority(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"base", errMCPUnavailable}, {"user", errMCPUnavailable}, {"revision", errMCPUnavailable},
		{"malformed", errMCPUnavailable}, {"legacy", errMCPUnavailable}, {"secret", errMCPUnavailable},
		{"profile", errMCPReadOnly}, {"namespace", errMCPReadOnly},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := mcpSettingsView()
			switch tc.name {
			case "malformed":
				view["base"] = object{"servers": []any{}}
			case "legacy":
				view["ns"] = "other"
			case "secret":
				view["secrets"] = []object{{"path": []string{"servers"}}}
			case "namespace":
				view["writable"] = false
			default:
				delete(view, tc.name)
			}
			c := profileClient(t, func(method string, args object) object {
				if method != "settings/describe" {
					t.Fatal("wrote without authority")
				}
				return describeMCP(view, tc.name != "profile")
			})
			if got, err := c.CreateMCPServer(t.Context(), 0, "docs", "https://example.test"); err != tc.want || got != nil {
				t.Fatal("ignored Host authority")
			}
		})
	}
}

func TestMCPSettingsWriteErrors(t *testing.T) {
	for _, tc := range []struct {
		code string
		want error
	}{
		{"settings/rejected", errMCPRejected}, {"settings/conflict", errMCPConflict},
		{"gateway/invocation-unavailable", errMCPUnavailable},
		{"private", errMCPUnverified}, {"lost", errMCPUnverified},
	} {
		t.Run(tc.code, func(t *testing.T) {
			writes := 0
			c := profileClient(t, func(method string, args object) object {
				if method == "settings/describe" {
					return describeMCP(mcpSettingsView(), true)
				}
				writes++
				if tc.code == "lost" {
					return nil
				}
				return object{"ok": false, "error": object{"code": tc.code, "message": "private", "details": object{"endpoint": method}}}
			})
			got, err := c.CreateMCPServer(t.Context(), 0, "docs", "https://example.test")
			if err != tc.want || got != nil || writes != 1 {
				t.Fatal("misreported or repeated a refused write")
			}
		})
	}
}

func TestMCPSettingsVerifyWrite(t *testing.T) {
	const address = "https://example.test/first"
	for _, change := range []string{"different path", "unexpected activation", "revision", "read error", "hidden after delete"} {
		t.Run(change, func(t *testing.T) {
			view := mcpSettingsView()
			user, current := mcpLayer(view, "user"), mcpLayer(view, "value")
			remove := change == "hidden after delete"
			if remove {
				user["docs"], current["docs"] = mcpHTTP(address, false), mcpHTTP(address, false)
			}
			writes := 0
			c := profileClient(t, func(method string, args object) object {
				if method == "settings/describe" {
					if writes > 0 && change == "read error" {
						return nil
					}
					return describeMCP(view, true)
				}
				writes++
				view["revision"] = 1
				route := mcpHTTP(address, false)
				switch change {
				case "different path":
					route["url"] = "https://example.test/second"
				case "unexpected activation":
					route["enabled"] = true
				case "revision":
					view["revision"] = 2
				case "hidden after delete":
					route["headers"] = object{"private": "private"}
				}
				user["docs"], current["docs"] = route, route
				return object{"ok": true, "value": object{"ns": mcpNamespace, "revision": 1}}
			})
			var err error
			if remove {
				_, err = c.RemoveMCPServer(t.Context(), 0, "docs")
			} else {
				_, err = c.CreateMCPServer(t.Context(), 0, "docs", address)
			}
			if err != errMCPUnverified || writes != 1 {
				t.Fatal("unverified change was reported as successful or retried")
			}
		})
	}
}
