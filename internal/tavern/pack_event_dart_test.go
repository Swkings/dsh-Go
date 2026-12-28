package tavern

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Dart binds one Go archive twice. Replay both plans against the admitted
// identities so each engine calculates its own wire names and consumption.
func TestDartTavernPackEvents(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	ext := storyFixture(t, localPackEvents)
	registry := ext["director"].(storyObject)["eventRules"].(storyObject)
	// A skipped first rule must not renumber either emitting handler.
	skip := storyObject{"id": "skip", "when": false, "do": []any{storyObject{"type": "notice", "text": "never"}}}
	registry["rules"] = append([]any{skip}, registry["rules"].([]any)...)
	for _, rule := range packRows(registry["rules"]) {
		rule["name"] = "航标 🌊 <&>"
	}
	manifest := storyObject{"formatVersion": 1, "packId": "bells", "packVersion": "1", "dshgo": ext}
	archive, err := encodePack(manifest, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pack, result := filepath.Join(dir, "bells.dshpack"), filepath.Join(dir, "events.json")
	if err := os.WriteFile(pack, archive, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_pack_events.dart", filepath.Join(dir, "dart"), pack, result)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Dart pack events: %v\n%s", err, output)
	}
	raw, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	var dart struct {
		Snapshot PackSnapshot
		Turns    []struct {
			RunID, Invocation string
			Targets, Effects  []any
			Events            []DirectorEvent
			Ledger            storyObject
		}
	}
	if err := json.Unmarshal(raw, &dart); err != nil || len(dart.Snapshot.Bindings) != 2 || len(dart.Turns) != 2 {
		t.Fatal("missing Dart event turns", err)
	}
	var sources []packDefinitionSource
	for _, b := range dart.Snapshot.Bindings {
		sources = append(sources, packDefinitionSource{b.BindingID, manifest})
	}
	c := composePackEvents(nil, directorPacks{dart.Snapshot}, sources)
	if len(c.handlers) != 4 {
		t.Fatal("wrong composed handler count", len(c.handlers))
	}
	var targets []any
	for _, h := range []packEventHandler{c.handlers[0], c.handlers[2]} {
		targets = append(targets, storyObject{"name": h.name, "wireName": h.wireName, "source": h.source.identity()})
	}
	var saved json.RawMessage
	for i, turn := range dart.Turns {
		if !stateEqual(targets, turn.Targets) || len(turn.Events) != 4 || len(turn.Effects) != []int{5, 3}[i] {
			t.Fatal("Dart target or once count", i)
		}
		proposals := make([]eventProposal, len(turn.Events))
		for j, e := range turn.Events {
			proposals[j] = eventProposal{fmt.Sprintf("%s:event:%d", turn.RunID, j), turn.RunID, e.Name, e.Data}
		}
		got := c.settle(saved, proposals, turn.Invocation)
		if !got.valid || len(got.issues) > 0 || !stateEqual(got.runtime, turn.Ledger) {
			t.Fatal("pack ledger mismatch", i)
		}
		// The host assigns these IDs after pure settlement.
		for _, row := range stateRows(turn.Effects) {
			delete(row, "effectId")
			delete(row, "invocationId")
		}
		if !stateEqual(got.effects, turn.Effects) {
			t.Fatal("literal actions or execution sources differ", i)
		}
		saved = encoded(got.runtime)
		again := c.settle(saved, proposals, "replay")
		if !again.valid || len(again.effects) > 0 || !stateEqual(again.runtime, turn.Ledger) {
			t.Fatal("replayed consumed proposal", i)
		}
	}
}
