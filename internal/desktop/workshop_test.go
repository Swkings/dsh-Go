package desktop

import (
	"testing"

	"github.com/Swkings/dsh-Go/internal/workshop"
)

func TestWorkshopOffline(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "APPDATA", "USERPROFILE"} {
		t.Setenv(key, dir)
	}
	var s Service
	out, err := s.Workshop(t.Context(), map[string]any{"action": "library"})
	if err != nil || out["canFiles"] != true || out["origin"] != workshop.Origin {
		t.Fatal("invalid library", err)
	}
	item := out["entries"].([]workshop.Entry)[0]
	_, err = s.Workshop(t.Context(), map[string]any{"action": "apply", "kind": item.Kind, "id": item.ID, "sha256": item.SHA})
	if err != nil {
		t.Fatal(err)
	}
	var restarted Service
	current, err := restarted.Workshop(t.Context(), map[string]any{"action": "appearance"})
	if err != nil || current[item.Kind] == nil {
		t.Fatal("selection lost", err)
	}
}
