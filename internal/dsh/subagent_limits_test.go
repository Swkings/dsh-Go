package dsh

import (
	"encoding/json"
	"os"
	"testing"
)

func subagentFixture(t *testing.T, namespace string) object {
	t.Helper()
	data, err := os.ReadFile("../../packages/dsh_client/test/fixtures/settings_describe.json")
	if err != nil {
		t.Fatal(err)
	}
	var desc object
	if json.Unmarshal(data, &desc) != nil {
		t.Fatal("invalid settings fixture")
	}
	for _, raw := range list(desc["namespaces"]) {
		if view := obj(raw); view["ns"] == namespace {
			return view
		}
	}
	t.Fatal("missing settings fixture", namespace)
	return nil
}

func TestSubagentLimits(t *testing.T) {
	view := subagentFixture(t, "subagent")
	desc := object{"writable": true, "namespaces": []any{view}}
	ctx := t.Context()
	writes := 0
	c := profileClient(t, func(method string, args object) object {
		if method == "settings/describe" {
			return object{"ok": true, "value": desc}
		}
		writes++
		if method != "settings/mutate" || args["ns"] != "subagent" || args["expectedRevision"] != view["revision"] || len(list(args["ops"])) != 1 {
			t.Fatal("wrong limits mutation")
		}
		op := obj(list(args["ops"])[0])
		if path := list(op["path"]); len(path) != 1 || path[0] != "maxDepth" {
			t.Fatal("wrong field")
		}
		user := obj(view["user"])
		current := obj(view["value"])
		switch writes {
		case 1:
			if op["op"] != "set" || op["value"] != float64(0) {
				t.Fatal("zero should be accepted")
			}
			user["maxDepth"], current["maxDepth"] = op["value"], op["value"]
		case 2:
			if op["op"] != "unset" {
				t.Fatal("default should clear the override")
			}
			delete(user, "maxDepth")
			current["maxDepth"] = obj(view["base"])["maxDepth"]
		default:
			t.Fatal("unexpected write")
		}
		view["revision"] = float64(writes)
		return object{"ok": true, "value": view}
	})
	fields, err := c.RuntimeFields(ctx)
	if err != nil || len(fields) != 2 || *fields[0].Min != 0 || *fields[1].Min != 1 || *fields[1].Step != 1 || *fields[0].Max != 9007199254740991 {
		t.Fatal("schema constraints missing", err)
	}
	for _, edit := range []RuntimeEdit{
		{Namespace: "subagent", Key: "maxDepth", Value: float64(-1)},
		{Namespace: "subagent", Key: "maxActiveSubagents", Value: float64(0)},
		{Namespace: "subagent", Key: "maxDepth", Value: 0.1},
		{Namespace: "subagent", Key: "maxDepth", Value: "2"},
		{Namespace: "subagent", Key: "maxDepth", Value: float64(1 << 53)},
		{Namespace: "subagent-model-selection-settings", Key: "enabled", Value: true},
	} {
		if _, err := c.EditRuntime(ctx, edit); err != errSettingRejected {
			t.Fatal("invalid edit", err)
		}
	}
	edit := RuntimeEdit{Namespace: "subagent", Key: "maxDepth", Value: float64(0)}
	if next, err := c.EditRuntime(ctx, edit); err != nil || next[0].Value != float64(0) || !next[0].Custom || next[1].Revision != 1 {
		t.Fatal("missing zero depth", err)
	}
	if _, err := c.EditRuntime(ctx, edit); err != errSettingConflict {
		t.Fatal("accepted stale edit", err)
	}
	edit.Revision, edit.Value = 1, float64(1)
	if next, err := c.EditRuntime(ctx, edit); err != nil || next[0].Value != float64(1) || next[0].Custom || next[0].Revision != 2 {
		t.Fatal("missing inherited depth", err)
	}
	obj(view["value"])["maxActiveSubagents"] = float64(42)
	edit.Revision = 2
	if _, err := c.EditRuntime(ctx, edit); err != errProfileReadOnly || writes != 2 {
		t.Fatal("ignored a namespace override", err)
	}
}
