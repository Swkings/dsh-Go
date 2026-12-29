package dsh

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
)

func cordisFixture() object {
	return object{"agentId": "owner", "pluginId": "clock", "currentPackageId": "v1",
		"packages": []any{
			object{"packageId": "v1", "name": " Clock ", "hasHostHalf": true},
			object{"packageId": "v2", "name": "Update", "hasClientHalf": true, "purpose": " Display time ", "code": "private"},
		}, "activeRun": object{"pluginRunId": "private-active", "packageId": "v1"},
	}
}

func TestCordisInventory(t *testing.T) {
	raw := cordisFixture()
	latest := object{"pluginRunId": "private-next", "packageId": "v2", "status": "failed",
		"error": object{"phase": "host-load", "message": "private", "stack": "private"}}
	raw["latestRun"] = latest
	c := profileClient(t, func(method string, args object) object {
		if method != "dynamicCordisRunner/inventory" || len(args) > 0 {
			t.Fatal("unexpected RPC")
		}
		return object{"ok": true, "value": []any{nil, object{"agentId": "other"}, raw}}
	})
	check := func(status, name string) CordisPlugin {
		t.Helper()
		panel, err := c.CordisInventory(t.Context())
		if err != nil || len(panel.Plugins) != 1 {
			t.Fatal("unexpected inventory", err)
		}
		wire, _ := json.Marshal(panel)
		if strings.Contains(string(wire), "private") {
			t.Fatal("plugin internals reached UI")
		}
		p := panel.Plugins[0]
		if p.Name != name || p.Status != status || p.Versions != 2 || p.Revision == "" {
			t.Fatal("unexpected row for", status)
		}
		return p
	}
	// A failed update can leave the old version alive.
	first := check("running", "Clock")
	if !first.Host || first.Client || first.Failure != "" {
		t.Fatal("failed attempt at another version was shown")
	}
	raw["nextPackageId"] = "v2"
	p := check("failed", "Update")
	if !p.Running || p.Host || !p.Client || p.Failure != "host-load" || p.Purpose != "Display time" {
		t.Fatal("wrong pending version")
	}
	latest["status"] = "awaiting-approval"
	check("awaiting-approval", "Update")
	delete(raw, "activeRun")
	latest["status"] = "starting-host"
	raw["nextPackageId"] = "unknown"
	check("starting", "Clock")
	delete(raw, "currentPackageId")
	latest["status"] = "stopped"
	check("idle", "Update")
	pkg := obj(list(raw["packages"])[1])
	pkg["name"], pkg["purpose"] = "private\nambiguous", "password=private"
	check("idle", "clock")
}

func TestCordisTransport(t *testing.T) {
	c := profileClient(t, func(string, object) object { t.Fatal("unauthorized request"); return nil })
	paired, tunnel := profileClient(t, nil), profileClient(t, nil)
	paired.paired = true
	tunnel.tunnel = &remote.Session{}
	c.cookie = nil
	for _, blocked := range []*Client{c, paired, tunnel} {
		if _, err := blocked.CordisInventory(t.Context()); err != errCordisUnsupported {
			t.Fatal(err)
		}
		if _, err := blocked.StopCordisPlugin(t.Context(), "x"); err != errCordisUnsupported {
			t.Fatal(err)
		}
		if _, err := blocked.RemoveCordisPlugin(t.Context(), "x"); err != errCordisUnsupported {
			t.Fatal(err)
		}
		if err := blocked.WatchCordis(t.Context(), nil); err != errCordisUnsupported {
			t.Fatal(err)
		}
	}
}

func TestCordisChange(t *testing.T) {
	for _, tc := range []struct {
		name     string
		remove   bool
		expected string
	}{
		{"stopped", false, "stopped"}, {"not-running", false, "not-running"},
		{"plugin-missing", false, "missing"}, {"plugin-missing", true, "missing"},
		{"removed", true, "removed"}, {"owner", true, "cordis/stale"},
		{"changed", true, "cordis/stale"}, {"restarted", false, "cordis/stale"},
		{"idle", false, "cordis/stale"}, {"lost", true, "cordis/unverified"},
		{"no-session", true, "cordis/no-session"}, {"malformed", false, "cordis/unverified"},
		{"still-running", false, "cordis/unverified"}, {"still-present", true, "cordis/unverified"},
		{"bad-row", true, "cordis/unverified"}, {"read-failed", true, "cordis/unverified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := cordisFixture()
			if tc.name == "idle" {
				delete(raw, "activeRun")
			}
			original, _ := cordisRow(raw)
			switch tc.name {
			case "owner":
				raw["agentId"] = "other"
			case "changed":
				obj(list(raw["packages"])[1])["packageId"] = "different"
			case "restarted":
				obj(raw["activeRun"])["pluginRunId"] = "different"
			}
			rows := []object{raw}
			writes := 0
			c := profileClient(t, func(method string, args object) object {
				if method == "dynamicCordisRunner/inventory" {
					if writes > 0 && tc.name == "read-failed" {
						return nil
					}
					return object{"ok": true, "value": rows}
				}
				writes++
				want := "dynamicCordisRunner/stopFromPanel"
				if tc.remove {
					want = "dynamicCordisRunner/undefineFromPanel"
				}
				if method != want || len(args) != 2 || args["agentId"] != "owner" || args["pluginId"] != "clock" {
					t.Fatal("wrong mutation")
				}
				result := object{"ok": true}
				switch tc.name {
				case "lost":
					return nil
				case "no-session":
					return object{"ok": false, "error": object{"code": "session/not-found", "message": "private"}}
				case "malformed":
					result = object{"reason": "plugin-missing"}
				case "removed":
					rows = []object{}
					result["wasRunning"] = true
				case "plugin-missing":
					rows = []object{}
					result = object{"ok": false, "reason": tc.name}
				case "bad-row":
					delete(raw, "agentId")
				case "not-running", "stopped":
					delete(raw, "activeRun")
					if tc.name == "not-running" {
						result = object{"ok": false, "reason": tc.name}
					}
				}
				return object{"ok": true, "value": result}
			})
			change := c.StopCordisPlugin
			if tc.remove {
				change = c.RemoveCordisPlugin
			}
			got, err := change(t.Context(), original.Revision)
			if err != nil {
				if err.Error() != tc.expected || got != nil {
					t.Fatal("unexpected failure", err)
				}
			} else if got.Outcome != tc.expected {
				t.Fatal("unexpected receipt", got.Outcome)
			}
			if writes > 1 || (writes == 0) != (tc.expected == "cordis/stale") {
				t.Fatal("mutation count", writes)
			}
		})
	}
}

func TestCordisEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := profileClient(t, nil)
		m := &mux{ready: make(chan struct{}), done: make(chan struct{})}
		c.mux = m
		close(m.ready)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		n := 0
		go func() { _ = c.WatchCordis(ctx, func() { n++ }) }()
		synctest.Wait()
		if n != 1 {
			t.Fatal("missing initial invalidation")
		}
		for _, name := range []string{"cordis/dynamic-package", "cordis/dynamic-retract", "cordis/request-run", "cordis/request-run-resolved", "cordis/other"} {
			m.hostEvent(ctx, object{"type": "emit", "event": name, "args": []any{object{"unknown": "private"}}})
			synctest.Wait()
		}
		if n != 5 {
			t.Fatal("wrong Cordis event set", n)
		}
		m.err = errDisconnected
		c.mux = &mux{ready: make(chan struct{}), done: make(chan struct{})}
		close(c.mux.ready)
		close(m.done)
		synctest.Wait()
		// Allow the reconnect timer to fire in virtual time.
		time.Sleep(time.Second)
		synctest.Wait()
		if n != 6 {
			t.Fatal("reconnection not reflected")
		}
	})
}
