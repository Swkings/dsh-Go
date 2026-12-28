package dsh

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestMCPRuntimeProjection(t *testing.T) {
	const private = "https://private.invalid/login"
	assertPrivate := func(view any) {
		t.Helper()
		raw, err := json.Marshal(view)
		if err != nil || strings.Contains(string(raw), "private") {
			t.Fatal("manager diagnostics reached the client")
		}
	}
	rows, err := mcpStatuses([]any{
		object{"name": private, "configured": true},
		object{"name": "docs", "configured": true, "status": object{"state": "connected", "toolCount": float64(2), "authorizationUrl": private}},
		object{"name": "cleanup", "configured": false, "status": object{"state": "failed", "reason": "cleanup", "result": object{"closeConfirmed": true, "cleanupError": private}}},
		object{"name": "future", "configured": true, "status": object{"state": private, "reason": private, "lastError": private}},
	})
	if err != nil || len(rows) != 3 || obj(rows[0]["status"])["toolCount"] != int64(2) || obj(rows[2]["status"])["state"] != "unknown" {
		t.Fatal("missing status", err)
	}
	assertPrivate(rows)
	cleanup := obj(obj(rows[1]["status"])["result"])
	if cleanup["closeConfirmed"] != true || cleanup["cleanupFailed"] != true || rows[1]["configured"] != false {
		t.Fatal("closure and cleanup should be independent")
	}
	if _, err = mcpStatuses(object{}); err == nil {
		t.Fatal("invalid snapshot accepted")
	}

	for _, ok := range []bool{true, false} {
		result, err := mcpProbeResult(object{"ok": ok, "durationMs": 0.5, "closeConfirmed": false, "cleanupError": private,
			"serverInfo": object{"name": private}, "authorization": object{"authorizationUrl": private}, "message": private,
			"stage": "list", "toolNames": []any{"visible", private}, "truncated": true})
		if err != nil || result.OK != ok || !result.CleanupFailed || result.CloseConfirmed || result.DurationMS != 0.5 {
			t.Fatal("wrong probe receipt", err)
		}
		assertPrivate(result)
		if ok && (!slices.Equal(result.ToolNames, []string{"visible"}) || !result.Truncated) ||
			!ok && (result.Stage != "list" || len(result.ToolNames) != 0) {
			t.Fatal("misclassified probe")
		}
	}
	if _, err = mcpProbeResult(object{"ok": true}); err == nil {
		t.Fatal("unconfirmed probe reported success")
	}
}
