package dsh_test

import (
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestProfileEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx := t.Context()
	c, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal("temporary login failed")
	}
	defer c.Close()

	// Independent raw-DEFLATE v1 fixture, with only appearance preferences.
	p, err := share.DecodeProfile([]byte(`{"dshgo":1,"kind":"profile","code":"Rc2xDgIhEIThd9kaCxsLnsFKE3sCg7c5biGweokX3l2wsZzkyz8HvcmeDa0sgSyVmiMnkKEGVZZnI3vQi097rmsrzmPuCg_RB2O_8sY6ApduptIF20-UiogKmZ6Cq-soxix65w_-3C9Op445BYQbSmKMQ4osLlHv_Qs.Dr64KAj-"}`))
	if err != nil {
		t.Fatal(err)
	}
	preview := func(want int) *dsh.ProfilePlan {
		t.Helper()
		plan, err := c.PreviewProfile(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Changes) != want || plan.Skipped != 0 {
			t.Fatalf("got %d changes, %d skipped; want %d changes", len(plan.Changes), plan.Skipped, want)
		}
		return plan
	}
	themeIDs := func(plan *dsh.ProfilePlan) []string {
		t.Helper()
		var ids []string
		for _, change := range plan.Changes {
			if change.Namespace == "ui-theme" {
				ids = append(ids, change.ID)
			}
		}
		if len(ids) != 2 {
			t.Fatal("expected two appearance settings")
		}
		return ids
	}
	plan, stale := preview(4), preview(4)
	results, err := c.ApplyProfile(ctx, plan, themeIDs(plan))
	if err != nil || len(results) != 1 || results[0] != (dsh.ProfileResult{Namespace: "ui-theme", Status: "applied", Count: 2}) {
		t.Fatalf("appearance mutation: %v %v", results, err)
	}
	if _, err := c.ApplyProfile(ctx, plan, themeIDs(plan)); err == nil || err.Error() != "profile/stale" {
		t.Fatalf("replay accepted: %v", err)
	}
	results, err = c.ApplyProfile(ctx, stale, themeIDs(stale))
	if err != nil || len(results) != 1 || results[0].Status != "conflict" {
		t.Fatalf("stale preview: %v %v", results, err)
	}
	rest := preview(2)
	results, err = c.ApplyProfile(ctx, rest, []string{rest.Changes[0].ID, rest.Changes[1].ID})
	if err != nil || len(results) != 2 || results[0].Status != "applied" || results[1].Status != "applied" {
		t.Fatalf("remaining settings: %v %v", results, err)
	}
	preview(0)
	describe, err := c.Call(ctx, "settings/describe", nil)
	if err != nil {
		t.Fatal("readback failed")
	}
	type object = map[string]any
	seen := 0
	for _, raw := range describe.(object)["namespaces"].([]any) {
		view := raw.(object)
		for _, setting := range p.Settings() {
			if view["ns"] != setting.Namespace {
				continue
			}
			for _, key := range []string{"user", "value"} {
				row, _ := view[key].(object)
				if row[setting.Field] != setting.Value {
					t.Fatalf("%s.%s missing from %s", setting.Namespace, setting.Field, key)
				}
			}
			seen++
		}
	}
	if seen != 4 {
		t.Fatal("missing user settings")
	}
	// A Host can drop the override completely when it equals the base.
	defaults, err := share.DecodeProfile([]byte("FYpBDoAgDAT_smc8kHjiGz5BizZKIbSaqOHv4m1mMi8uBO-wsywIKDVHPggOSmYsqyK8OHmwjRL9XCpFqiRzN-itRqnfMYtN_PTmx9baBw._wESbMCl"))
	if err != nil {
		t.Fatal(err)
	}
	restore, err := c.PreviewProfile(ctx, defaults)
	if err != nil {
		t.Fatal(err)
	}
	results, err = c.ApplyProfile(ctx, restore, themeIDs(restore))
	if err != nil || len(results) != 1 || results[0].Status != "applied" {
		t.Fatalf("restore base values: %v %v", results, err)
	}
	preview(2)
}
