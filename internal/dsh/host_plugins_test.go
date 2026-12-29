package dsh

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
)

func TestHostPluginsProjection(t *testing.T) {
	client := profileClient(t, func(method string, args object) object {
		if method != "pluginManager/listBundles" || len(args) != 0 {
			t.Fatal("wrong inventory request")
		}
		return object{"ok": true, "value": []object{
			{"name": "optional", "enabled": false, "optional": true, "source": "private registry", "version": "1", "description": "Voice"},
			{"name": "missing", "enabled": false, "availability": "missing"},
			{"name": "active", "enabled": true, "official": true, "availability": "missing", "error": object{"code": "not-bundle", "diagnostic": "private path"}},
			{"name": "locked", "enabled": true, "readOnlyReason": "management-required"},
			{"name": "private\nlabel", "enabled": false},
			{"name": "blocked", "enabled": true, "readOnlyReason": "private reason", "description": "password=private", "error": object{"code": "private"}},
			{"name": "duplicate", "enabled": true}, {"name": "duplicate", "enabled": false, "installed": true, "availability": "missing"},
		}}
	})
	list, err := client.ReadHostPlugins(t.Context(), true)
	if err != nil || len(list.Items) != 7 {
		t.Fatal("wrong bundle list", err)
	}
	for i, item := range list.Items {
		if item.ArchiveConflict != (i != 1) {
			t.Fatal("unexpected local archive conflict", i)
		}
		if (item.Revision != "") != (i == 0 || i == 2) {
			t.Fatal("wrong edit capability", i)
		}
	}
	if list.Items[0].Description != "Voice" || list.Items[1].ReadOnlyReason != "not-installed" || list.Items[2].Issue != "not-bundle" || list.Items[3].ReadOnlyReason != "management-required" {
		t.Fatal("diagnostics lost")
	}
	data, _ := json.Marshal(list)
	if strings.Contains(string(data), "private") {
		t.Fatal("private fields escaped projection")
	}
}

func TestHostPluginsChange(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bundles bool
		want    string
	}{
		{"bundle", true, "applied"}, {"loader", false, "applied"},
		{"priority", false, "overridden"}, {"restart", false, "restart-required"},
		{"failed", true, "failed"}, {"denied", false, "plugins/denied"},
		{"lost", true, "plugins/unverified"}, {"missing-readback", false, "plugins/unverified"},
		{"unchanged", false, "plugins/unverified"}, {"wrong-target", true, "plugins/unverified"},
		{"changed-version", true, "plugins/stale"}, {"changed-availability", true, "plugins/stale"}, {"changed-source", true, "plugins/stale"},
		{"changed-id", false, "plugins/stale"}, {"readonly", true, "plugins/stale"},
		{"already", false, "plugins/stale"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := object{"moduleName": "same", "entryId": "first", "patchId": "p", "enabled": false, "fiberPhase": "pending"}
			key, id, read, write := "id", "first", "pluginManager/listPlugins", "pluginManager/setPluginEnabled"
			if tc.bundles {
				input = object{"name": "demo", "version": "1", "source": "local", "enabled": false, "optional": true}
				key, id, read, write = "name", "demo", "pluginManager/listBundles", "pluginManager/setBundleEnabled"
			}
			original, _ := hostPlugin(input, tc.bundles)
			switch tc.name {
			case "changed-availability":
				input["availability"] = "missing"
			case "changed-version":
				input["version"] = "2"
			case "changed-source":
				input["source"] = "other"
			case "changed-id":
				input["patchId"] = "changed"
			case "readonly":
				input["readOnlyReason"] = "management-required"
			case "already":
				input["enabled"] = true
			}
			writes := 0
			c := profileClient(t, func(method string, args object) object {
				if method == read {
					if writes > 0 && tc.name == "missing-readback" {
						return nil
					}
					rows := []object{input}
					if !tc.bundles {
						rows = append(rows, object{"moduleName": "same", "entryId": "other", "enabled": false})
					}
					return object{"ok": true, "value": rows}
				}
				writes++
				if method != write || !reflect.DeepEqual(args, object{key: id, "enabled": true}) {
					t.Fatal("wrong plugin identity")
				}
				receipt := object{"stage": "enable", "target": id, "enabled": true, "application": "applied"}
				switch tc.name {
				case "denied":
					return object{"ok": false, "error": object{"code": "gateway/forbidden", "message": "private"}}
				case "lost":
					return nil
				case "unchanged":
				case "wrong-target":
					receipt["target"] = "different"
				case "priority":
					receipt["application"] = "overridden"
				case "restart":
					receipt["application"] = "restart-required"
					receipt["restartReason"] = "no-hmr"
				case "failed":
					receipt["application"] = "failed"
					receipt["error"] = object{"code": "incompatible-version", "diagnostic": "private"}
				default:
					input["enabled"] = true
					input["fiberPhase"] = "active"
				}
				return object{"ok": true, "value": receipt}
			})
			after, err := c.SetHostPlugin(t.Context(), tc.bundles, original.Revision, true)
			if err != nil {
				if after != nil || err.Error() != tc.want {
					t.Fatal("unexpected result", err)
				}
			} else if after.Application != tc.want || after.Items[0].Enabled != (tc.want == "applied") {
				t.Fatal("unexpected application", after.Application)
			} else if tc.name == "failed" && after.Issue != "incompatible-version" || tc.name == "restart" && after.Issue != "no-hmr" {
				t.Fatal("lost host diagnostic")
			}
			if writes > 1 || (writes == 0) != (tc.want == "plugins/stale") {
				t.Fatal("mutation count", writes)
			}
		})
	}
}

func TestHostPluginsOverlap(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	c := profileClient(t, func(method string, args object) object {
		if method != "pluginManager/listBundles" {
			t.Fatal("unexpected concurrent request")
		}
		close(started)
		<-release
		return object{"ok": true, "value": []object{}}
	})
	done := make(chan error, 1)
	go func() { _, err := c.SetHostPlugin(t.Context(), true, "old", true); done <- err }()
	<-started
	_, err := c.SetHostPlugin(t.Context(), false, "entry", true)
	close(release)
	if err != errPluginsBusy || <-done != errPluginsStale {
		t.Fatal("overlapping bundle and entry edits")
	}
}

func TestHostPluginsEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := profileClient(t, nil)
		m := &mux{ready: make(chan struct{}), done: make(chan struct{})}
		c.mux = m
		close(m.ready)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var plugins, cordis int
		go func() { _ = c.WatchHostPlugins(ctx, func() { plugins++ }) }()
		go func() { _ = c.WatchCordis(ctx, func() { cordis++ }) }()
		synctest.Wait()
		for _, name := range []string{"plugin-manager/install-state", "plugin-manager/install-log", "plugin-manager/changed"} {
			m.hostEvent(ctx, object{"type": "emit", "event": name, "args": []any{object{"text": "private"}}})
			synctest.Wait()
		}
		if plugins != 2 || cordis != 1 {
			t.Fatal("mixed plugin event scopes")
		}
	})
}
