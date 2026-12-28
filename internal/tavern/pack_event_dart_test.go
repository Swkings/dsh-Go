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
	first := packRows(registry["rules"])[0]
	first["do"] = append(first["do"].([]any), storyObject{"type": "prompt", "text": "next {{user}}"})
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
			RunID, Invocation          string
			Targets, Effects, Consumed []any
			Delivered                  int
			Events                     []DirectorEvent
			Ledger                     storyObject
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
	cfg := &packEventConfig{c, c.snapshot(directorPacks{dart.Snapshot}, sources)}
	doc := tree{{Row: fields{}, PackPromptGrant: &packPromptGrant{Registry: cfg.registry(c), ID: "local"}}}
	for i, turn := range dart.Turns {
		if !stateEqual(targets, turn.Targets) || len(turn.Events) != 4 || len(turn.Effects) != []int{7, 3}[i] || turn.Delivered != 2*i {
			t.Fatal("Dart target or once count", i)
		}
		proposals := make([]eventProposal, len(turn.Events))
		for j, e := range turn.Events {
			proposals[j] = eventProposal{fmt.Sprintf("%s:event:%d", turn.RunID, j), turn.RunID, e.Name, e.Data}
		}
		leaf := doc.leaf()
		saved := doc.storyState(leaf)
		active := cfg.admitted(doc, leaf)
		ev := &packEventTurn{config: cfg, composition: active, proposals: proposals}
		p := &stateTurn{saved: saved}
		ev.offerPrompts(doc, leaf, p)
		if len(p.slots) != turn.Delivered {
			t.Fatal("different offered prompt count", i)
		}
		for _, slot := range p.slots {
			if slot.Content != "next {{user}}" || slot.Role != "system" || slot.Order != 202 || slot.Depth != 1 {
				t.Fatal("wrong prompt placement")
			}
			slot.literal.sent = true
		}
		child := doc.append(leaf, fields{})
		if err := ev.publish(doc, child, saved, turn.Invocation); err != nil {
			t.Fatal(err)
		}
		raw := doc[child].macroState()[packRuntimeKey]
		if !stateEqual(storyJSON(raw), turn.Ledger) {
			t.Fatal("pack ledger mismatch", i)
		}
		own := storyJSON(doc[child].Row["extra"]).(storyObject)["dshgo"].(storyObject)
		if !stateEqual(own["directorEventEffects"], turn.Effects) || !stateEqual(own["directorEventPackPendingConsumed"], turn.Consumed) {
			t.Fatal("literal actions or execution sources differ", i)
		}
		again := active.settle(raw, proposals, "replay")
		if !again.valid || len(again.effects) > 0 || !stateEqual(again.runtime, turn.Ledger) {
			t.Fatal("replayed consumed proposal", i)
		}
	}
}
