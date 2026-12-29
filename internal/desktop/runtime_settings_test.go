package desktop

import (
	"net/url"
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestRuntimeSettingsEngine(t *testing.T) {
	base, secret := testengine.Start(t)
	ctx := t.Context()
	connect := func(s *Service) {
		t.Helper()
		if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(secret)); err != nil {
			t.Fatal("test connection failed")
		}
	}
	s := New(func(string, any) {})
	other := New(func(string, any) {})
	defer s.ServiceShutdown()
	defer other.ServiceShutdown()
	connect(s)
	connect(other)
	read := func(s *Service) *RuntimeSettings {
		t.Helper()
		state, err := s.ReadRuntimeSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	find := func(snapshot *RuntimeSettings, key string) dsh.RuntimeField {
		t.Helper()
		for _, f := range snapshot.Fields {
			if f.Key == key {
				return f
			}
		}
		t.Fatal("setting missing", key)
		return dsh.RuntimeField{}
	}
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"maxParallelToolCalls", float64(3)}, {"timeoutMs", float64(50000)}, {"personaPrefix", "two\nlines"}, {"enabled", false},
		{"maxDepth", float64(0)}, {"maxActiveSubagents", float64(2)},
	} {
		first, second := read(s), read(other)
		f := find(first, tc.key)
		if f.Value == tc.value && tc.key == "enabled" {
			tc.value = true
		}
		edit := dsh.RuntimeEdit{Namespace: f.Namespace, Key: f.Key, Revision: f.Revision, Value: tc.value}
		changed, err := s.EditRuntimeSetting(ctx, first.Connection, edit)
		if err != nil {
			t.Fatalf("change %s: %v", tc.key, err)
		}
		next := find(changed, tc.key)
		if !next.Custom || next.Value != tc.value || next.Revision == f.Revision || find(read(other), tc.key).Value != tc.value {
			t.Fatal("missing write", tc.key)
		}
		if _, err := other.EditRuntimeSetting(ctx, second.Connection, edit); err == nil || err.Error() != "settings/conflict" {
			t.Fatalf("stale edit: %v", err)
		}
		edit.Reset = true
		edit.Revision = next.Revision
		got, err := s.EditRuntimeSetting(ctx, first.Connection, edit)
		if err != nil {
			t.Fatalf("reset %s: %v", tc.key, err)
		}
		if restored := find(got, tc.key); restored.Value != f.Value || restored.Custom {
			t.Fatal("not reset", tc.key)
		}
	}
	stale := read(s)
	s.Disconnect()
	connect(s)
	if _, err := s.EditRuntimeSetting(ctx, stale.Connection, dsh.RuntimeEdit{}); err != errProfileStale {
		t.Fatal("edit crossed a connection")
	}
}
