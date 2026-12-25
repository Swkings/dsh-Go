package dsh

import (
	"errors"
	"testing"
)

func TestRuntimeSettingScope(t *testing.T) {
	const key = "timeoutMs"
	view := profileView("pwsh-sandbox", key)
	desc := object{"writable": true, "namespaces": []any{view, profileView("providers", "timeoutMs")}}
	c := profileClient(t, func(method string, _ object) object {
		if method != "settings/describe" {
			t.Fatalf("unexpected write via %s", method)
		}
		return object{"ok": true, "value": desc}
	})
	ctx := t.Context()
	fields, err := c.RuntimeFields(ctx)
	if err != nil || len(fields) != 1 || fields[0].Namespace != "pwsh-sandbox" || *fields[0].Min != 10 || *fields[0].Step != 2 {
		t.Fatal("PowerShell schema or namespace isolation", err)
	}
	for _, edit := range []RuntimeEdit{
		{Namespace: "pwsh-sandbox", Key: key, Revision: 3, Value: float64(11)},
		{Namespace: "pwsh-sandbox", Key: key, Revision: 3, Value: "14"},
		{Namespace: "providers", Key: key, Revision: 3, Reset: true},
		{Namespace: "pwsh-sandbox", Key: "cwd", Revision: 3, Reset: true},
	} {
		if _, err := c.EditRuntime(ctx, edit); !errors.Is(err, errSettingRejected) {
			t.Fatalf("invalid edit was not rejected: %v", err)
		}
	}
	desc["writable"] = false
	fields, err = c.RuntimeFields(ctx)
	if err != nil || len(fields) != 1 || fields[0].Writable {
		t.Fatal("read-only setting not shown")
	}
	edit := RuntimeEdit{Namespace: "pwsh-sandbox", Key: key, Revision: 3, Value: float64(16)}
	if _, err := c.EditRuntime(ctx, edit); err != errProfileReadOnly {
		t.Fatal(err)
	}
	view["secrets"] = []any{object{"path": []any{key}}}
	if fields, err := c.RuntimeFields(ctx); err != nil || len(fields) != 0 {
		t.Fatal("exposed secret setting")
	}
}

func TestRuntimeSettingReceipts(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{{"lost", errSettingUnknown}, {"unchanged", errSettingUnverified}} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			c := profileClient(t, func(method string, args object) object {
				if method == "settings/mutate" {
					writes++
					if tc.name == "lost" {
						return nil
					}
					return object{"ok": true}
				}
				return object{"ok": true, "value": object{"writable": true, "namespaces": []any{profileView("agent-loop", "maxParallelToolCalls")}}}
			})
			_, err := c.EditRuntime(t.Context(), RuntimeEdit{Namespace: "agent-loop", Key: "maxParallelToolCalls", Revision: 3, Value: float64(16)})
			if err != tc.want || writes != 1 {
				t.Fatalf("%v, %d writes", err, writes)
			}
		})
	}
}
