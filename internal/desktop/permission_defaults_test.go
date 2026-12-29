package desktop

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestPermissionDefaultsEngine(t *testing.T) {
	patch := filepath.Join(t.TempDir(), "isolated.json")
	if err := os.WriteFile(patch, []byte(`[
		{"id":"session-title-llm","disabled":true},
		{"id":"session-telemetry-otel","disabled":true},
		{"id":"desktop-product-telemetry","disabled":true}
	]`), 0600); err != nil {
		t.Fatal(err)
	}
	base, secret := testengine.Start(t, "--patch", patch)
	ctx := t.Context()
	s := New(nil)
	defer s.ServiceShutdown()
	connect := func() {
		if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(secret)); err != nil {
			t.Fatal("isolated Host login failed")
		}
	}
	connect()
	c, connection, err := s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	start, err := s.ReadPermissionDefaults(ctx, connection)
	if err != nil || !start.Writable || start.DefaultPreset != "workspace-write" {
		t.Fatal("missing Host default", err)
	}
	create := func() string {
		t.Helper()
		id, err := c.Create(ctx, t.TempDir(), "")
		if err != nil {
			t.Fatal("isolated session creation failed")
		}
		return id
	}
	check := func(id, want string) {
		t.Helper()
		type obj = map[string]any
		v, err := c.Call(ctx, "session/projections", obj{"request": obj{"sessionId": id}})
		if err != nil {
			t.Fatal("could not read Host session permissions")
		}
		if v.(obj)["values"].(obj)["permissions"].(obj)["currentValue"] != want {
			t.Error("wrong effective session preset, wanted", want)
		}
	}
	existing := create()
	updated, err := s.SetPermissionDefault(ctx, connection, start.Revision, "read-only", false)
	if err != nil || updated.DefaultPreset != "read-only" || updated.Revision == start.Revision {
		t.Fatal("change was not acknowledged", err)
	}
	_, err = s.SetPermissionDefault(ctx, connection, start.Revision, "workspace-write", false)
	if err == nil || err.Error() != "settings/conflict" {
		t.Fatal("stale revision accepted", err)
	}
	newSession := create()
	check(existing, start.DefaultPreset)
	check(newSession, "read-only")

	// Reproduce the previous Flutter release's accidental session-only default.
	if _, err = c.Call(ctx, "settings/mutate", commandObject{
		"ns": "permission", "expectedRevision": updated.Revision,
		"ops": []commandObject{{"op": "set", "path": []string{"defaultPreset"}, "value": "auto"}},
	}); err != nil {
		t.Fatal("could not seed the obsolete default")
	}
	invalid, err := s.ReadPermissionDefaults(ctx, connection)
	if err != nil || !invalid.InvalidDefault || !invalid.Writable || len(invalid.Options) != 0 {
		t.Fatal("old Auto default was not recoverable", err)
	}
	s.Disconnect()
	connect()
	_, err = s.SetPermissionDefault(ctx, connection, invalid.Revision, "", true)
	if !errors.Is(err, errDisconnected) {
		t.Fatal("an old confirmation crossed a reconnect", err)
	}
	c, connection, err = s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := s.SetPermissionDefault(ctx, connection, invalid.Revision, "", true)
	if err != nil || restored.InvalidDefault || restored.DefaultPreset != start.DefaultPreset {
		t.Fatal("Host recovery unverified", err)
	}
	check(existing, start.DefaultPreset)
	check(newSession, "read-only")
	check(create(), start.DefaultPreset)
}
