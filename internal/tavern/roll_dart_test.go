package tavern

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDartTavernRolls(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_rolls.dart", dir)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Dart rolls: %v\n%s", err, output)
	}

	var fixture struct {
		Tools     json.RawMessage
		Arguments []string
		Receipts  []json.RawMessage
		Draws     int
	}
	raw, err := os.ReadFile(filepath.Join(dir, "rolls.json"))
	if err != nil || json.Unmarshal(raw, &fixture) != nil || len(fixture.Arguments) != 14 || len(fixture.Receipts) != len(fixture.Arguments) {
		t.Fatal("incomplete Dart roll exchange", err)
	}
	if !reflect.DeepEqual(storyJSON(fixture.Tools), storyJSON(encoded([]storyObject{rollTool()}))) {
		t.Fatal("roll tool declaration differs")
	}
	run, _ := rollSession(t)
	defer run.end()
	draws := 0
	draw := func(sides int) int { draws++; return (draws - 1) % sides }
	for i, args := range fixture.Arguments {
		key := rollKey{"local", fmt.Sprintf("probe-%d", i), 1, i}
		r, err := run.recordRoll(t.Context(), key, []byte(args), draw, save)
		if err != nil || r.ExecutionID == "" {
			t.Fatalf("roll %d: %v", i, err)
		}
		// Both engines issue their own identity, never the provider's ID.
		want := storyJSON(fixture.Receipts[i]).(storyObject)
		id, _ := want["executionId"].(string)
		want["executionId"] = r.ExecutionID
		if id == "" || id == key.CallID || r.ExecutionID == key.CallID || !reflect.DeepEqual(want, storyJSON(encoded(r))) {
			t.Fatalf("roll %d differs from Dart", i)
		}
	}
	if draws != fixture.Draws {
		t.Fatal("different number of random draws")
	}
}
