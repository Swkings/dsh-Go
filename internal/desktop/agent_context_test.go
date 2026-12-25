package desktop

import (
	"path/filepath"
	"testing"
)

// Both the paired gateway and account tunnel defer authorization to the
// destination AgentHub. A missing session must never fall back to local I/O.
func checkAgentContextRoutes(t *testing.T, call func(string, map[string]any) (map[string]any, error)) {
	t.Helper()
	args := map[string]any{"key": "missing/session", "path": filepath.Join(t.TempDir(), "AGENTS.md"), "text": ""}
	for _, op := range []string{"handoff", "inventory", "instruction-file", "instruction-file-save"} {
		if _, err := call(op, args); err == nil || err.Error() != "not-live" {
			t.Fatal(op, "did not reach the remote live-session check", err)
		}
	}
}
