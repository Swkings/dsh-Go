package tavern

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Dart binds the Go archive twice unless it supplies a unique root or story.
// Replay both plans against the admitted identities so each engine
// calculates its own wire names and consumption.
func TestDartTavernPackEvents(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	for _, mode := range []string{
		"local", "ordinary state", "native", "mixed host", "mixed root", "split fields",
		"override field", "override host", "combined", "story host", "story pack", "same story", "override story",
		"native story", "split story", "host state story",
	} {
		t.Run(mode, func(t *testing.T) { compareDartPackEvents(t, root, mode) })
	}
}

func compareDartPackEvents(t *testing.T, root, mode string) {
	withStory := strings.Contains(mode, "story")
	combined := mode == "combined" || mode == "story host"
	sameStory, overrideStory := mode == "same story", mode == "override story"
	native := mode == "native" || mode == "native story"
	patchField := mode == "split fields" || mode == "override field" || mode == "split story"
	mixedRoot, mixedHost := mode == "mixed root" || patchField, mode == "mixed host" || mode == "override host" || mode == "host state story"
	packState := native || mixedRoot || mixedHost
	ordinary := mode == "ordinary state" || combined || packState
	ext := storyFixture(t, localPackEvents)
	card := storyFixture(t, ordinaryEventHost)
	var host storyObject
	if ordinary {
		ext = storyFixture(t, ordinaryEventRules)
		host = card["extensions"].(storyObject)["dshgo"].(storyObject)
	}
	if combined {
		host["director"] = storyFixture(t, `{"eventRules":{"v":1,"rules":[
		  {"id":"private-mixed","name":"航标 🌊 <&>","once":true,"when":{"==":[{"var":"cargo"},2]},
		  "do":[{"type":"state","ops":[{"op":"add","path":"/cargo","value":5,"why":"load"}]},
		  {"type":"notice","text":"host arrival"},{"type":"prompt","text":"next {{user}}"}]}]}}`)
	}
	if mode == "story host" {
		// The first chapter requires the card and both bound proposals,
		// including the repeated handler's final state operation.
		host["story"] = storyFixture(t, `{"acts":[{"id":"dock","when":{"==":[{"var":"cargo"},16]}},{"id":"sea"}]}`)
	}
	const chapter = `{"acts":[{"id":"dock","maxTurns":1},{"id":"sea"}]}`
	if sameStory {
		ext["story"] = storyFixture(t, chapter)
	} else if overrideStory {
		ext["story"] = storyFixture(t, `{"outline":"old-outline","acts":[{"id":"old"}]}`)
	}
	manifest := storyObject{"formatVersion": 1, "packId": "bells", "packVersion": "1", "dshgo": ext}
	var childPatch storyObject
	if packState {
		manifest = nativeEventManifest(t, "1")
		ext = manifest["dshgo"].(storyObject)
		if patchField || mode == "override host" {
			childPatch = splitEventField(manifest)
		}
		if mixedHost {
			removeEventRoot(manifest)
			if mode == "override host" {
				// The same pack is bound twice. Dart records both the first
				// binding and the host as predecessors of the winning patch.
				manifest["schemaPatches"] = []any{childPatch}
			}
		} else {
			host = nil
		}
	}
	if mode == "override field" || mode == "override host" {
		// Without the override, the guard fails and the field is
		// writable by rules. Both the initial value and policy must win.
		base := ext
		if mixedHost {
			base = host
		}
		schema := base["state"].(storyObject)["schema"].(storyObject)
		schema["properties"].(storyObject)["locked"] = storyObject{"type": "integer", "default": 4}
	}
	// Only the final event operation reaches these values.
	const condition = `{"acts":[{"id":"dock","when":{"==":[{"var":"cargo"},%d]}},{"id":"sea"}]}`
	switch mode {
	case "native story":
		ext["story"] = storyFixture(t, fmt.Sprintf(condition, 7))
	case "split story":
		ext["story"] = storyFixture(t, `{"acts":[{"id":"old"}]}`)
	case "host state story":
		host["story"] = storyFixture(t, fmt.Sprintf(condition, 13))
	}
	registry := ext["director"].(storyObject)["eventRules"].(storyObject)
	first := packRows(registry["rules"])[0]
	first["do"] = append(first["do"].([]any), storyObject{"type": "prompt", "text": "next {{user}}"})
	// A skipped first rule must not renumber either emitting handler.
	skip := storyObject{"id": "skip", "when": false, "do": []any{storyObject{"type": "notice", "text": "never"}}}
	registry["rules"] = append([]any{skip}, registry["rules"].([]any)...)
	for _, rule := range packRows(registry["rules"]) {
		rule["name"] = "航标 🌊 <&>"
	}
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
	var extra storyObject
	bindings := 2
	if mode == "story pack" || overrideStory {
		extra = storyObject{"formatVersion": 1, "packId": "voyage", "packVersion": "story", "dshgo": storyObject{"story": storyFixture(t, chapter)}}
		if overrideStory {
			// Both registries remain live even though the last story wins.
			extra["dshgo"].(storyObject)["director"] = ext["director"]
		}
	} else if mixedRoot {
		extra = storyCopy(manifest).(storyObject)
		extra["packId"], extra["packVersion"] = "harbor", "rules"
		removeEventRoot(extra)
		if mode == "split story" {
			extra["dshgo"].(storyObject)["story"] = storyFixture(t, fmt.Sprintf(condition, 12))
		}
		if patchField {
			extra["schemaPatches"] = []any{childPatch}
		}
	}
	if extra != nil {
		raw, err := encodePack(extra, nil)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "extra.dshpack")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		cmd.Args = append(cmd.Args, path)
		bindings++
	}
	if native || mixedRoot || sameStory || overrideStory {
		cmd.Args = append(cmd.Args, "native")
		bindings--
	} else if ordinary {
		path := filepath.Join(dir, "card.json")
		if err := os.WriteFile(path, encoded(storyObject{"spec": "chara_card_v3", "spec_version": "3.0", "data": card}), 0600); err != nil {
			t.Fatal(err)
		}
		cmd.Args = append(cmd.Args, path)
	}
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
			HostLedger                 storyObject
			HostConsumed               []any
			Value                      storyObject
			Runtime                    any
			StateEffects               []any
			Story                      storyObject
			StoryEffects               []any
		}
	}
	if err := json.Unmarshal(raw, &dart); err != nil || len(dart.Snapshot.Bindings) != bindings || len(dart.Turns) != 2 {
		t.Fatal("missing Dart event turns", err)
	}
	var sources []packDefinitionSource
	for _, b := range dart.Snapshot.Bindings {
		source := manifest
		if b.PackRef.PackVersion != "1" {
			source = extra
		}
		sources = append(sources, packDefinitionSource{b.BindingID, source})
	}
	c := composePackEvents(host, directorPacks{dart.Snapshot}, sources)
	perSource := 2
	wantEffects := []int{7, 3}
	if ordinary {
		perSource = 3 // The skipped rule is evaluated against the staged state.
		wantEffects = []int{4, 0}
	}
	packTargets := 2
	if sameStory {
		packTargets = 1
		wantEffects = []int{4, 2}
	} else if native {
		packTargets = 1
		wantEffects = []int{2, 0}
	}
	if (c.story != nil) != withStory {
		t.Fatal("wrong story declaration")
	}
	if len(c.handlers) != perSource*packTargets {
		t.Fatal("wrong composed handler count", len(c.handlers))
	}
	var targets []any
	wantCargo := []int{11, 14}
	if native {
		wantCargo = []int{7, 9}
	} else if mixedRoot {
		wantCargo = []int{12, 15}
	} else if mixedHost {
		wantCargo = []int{13, 16}
	}
	if combined {
		wantEffects = []int{6, 0}
		wantCargo = []int{16, 19}
		name := c.legacy.handlers[0].name
		targets = append(targets, storyObject{"name": name, "wireName": name, "source": storyObject{"kind": "legacy"}})
	}
	for j := 0; j < len(c.handlers); j += perSource {
		h := c.handlers[j]
		targets = append(targets, storyObject{"name": h.name, "wireName": h.wireName, "source": h.source.identity()})
	}
	cfg := &packEventConfig{c, c.snapshot(directorPacks{dart.Snapshot}, sources)}
	doc := tree{{Row: fields{}}}
	if ordinary {
		initial, ok, _ := stateInitial(c.root, c.hostState)
		if !ok {
			t.Fatal("missing state defaults")
		}
		saved := fields{"messageVariables": encoded(storyObject{"dshgo": initial})}
		if packState {
			c.native.adopt(doc, saved)
		}
		doc[0].Row["chat_metadata"] = encoded(saved)
		doc[0].PackStateGrant = &packEventGrant{Registry: cfg.stateRegistry(doc, 0), ID: "state"}
	}
	doc[0].PackPromptGrant = &packEventGrant{Registry: cfg.promptRegistry(doc, 0), ID: "local"}
	for i, turn := range dart.Turns {
		if !stateEqual(targets, turn.Targets) || len(turn.Events) != packTargets+2 || len(turn.Effects) != wantEffects[i] || turn.Delivered != len(targets)*i {
			t.Fatal("Dart target or once count", i, len(turn.Targets), len(turn.Events), len(turn.Effects), turn.Delivered)
		}
		proposals := make([]eventProposal, len(turn.Events))
		for j, e := range turn.Events {
			proposals[j] = eventProposal{fmt.Sprintf("%s:event:%d", turn.RunID, j), turn.RunID, e.Name, e.Data}
		}
		leaf := doc.leaf()
		saved := doc.storyState(leaf)
		active := cfg.admitted(doc, leaf)
		ev := &packEventTurn{config: cfg, composition: active, proposals: proposals}
		p := &stateTurn{saved: saved, packEvents: ev}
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
		if packState {
			p.config = c.native
			p.addSession(startPackStateSession(c.native.composition, c.native.active, saved), c.native.definition())
		} else if ordinary {
			p.prepareSession(c.hostState)
		}
		if err := p.settleInvocation(doc, child, true, turn.Invocation); err != nil {
			t.Fatal(err)
		}
		if withStory {
			story := cfg.storyConfig()
			if packState {
				story = c.native.storyConfig()
			}
			run := modelTurn{t: doc, packs: &packTurn{story: story}}
			if err := run.settleStory(child); err != nil {
				t.Fatal(err)
			}
			own := storyJSON(doc[child].Row["extra"]).(storyObject)["dshgo"].(storyObject)
			progress, _ := storyJSON(doc.storyState(child)[storyKey]).(storyObject)
			if progress["actId"] != "sea" || turn.Story["actId"] != "sea" {
				t.Fatal("story missed event effects", i, progress, turn.Story)
			}
			// Invocation IDs are independently minted by the two engines.
			for j, effect := range packRows(own["storyEffects"]) {
				if effect["invocationId"] != progress["lastInvocationId"] || effect["effectId"] != fmt.Sprintf("%s:story:%d", progress["lastInvocationId"], j) {
					t.Fatal("wrong chapter invocation")
				}
				effect["invocationId"] = turn.Story["lastInvocationId"]
				effect["effectId"] = fmt.Sprintf("%s:story:%d", turn.Story["lastInvocationId"], j)
			}
			progress["lastInvocationId"] = turn.Story["lastInvocationId"]
			if !stateEqual(progress, turn.Story) || !stateEqual(own["storyEffects"], turn.StoryEffects) {
				t.Fatal("story progress or chapter effects differ", i)
			}
		}
		saved = doc.storyState(child)
		raw := saved[packRuntimeKey]
		if !stateEqual(storyJSON(raw), turn.Ledger) {
			t.Fatal("pack ledger mismatch", i)
		}
		own := storyJSON(doc[child].Row["extra"]).(storyObject)["dshgo"].(storyObject)
		if combined && (!stateEqual(storyJSON(saved[eventKey]), turn.HostLedger) || !stateEqual(own["directorEventPendingConsumed"], turn.HostConsumed)) {
			t.Fatal("card ledger or pending consumption differs", i)
		}
		if ordinary {
			vars := storyJSON(saved["messageVariables"]).(storyObject)
			if !stateEqual(turn.Value, storyObject{"cargo": wantCargo[i], "locked": 7}) || !stateEqual(vars["dshgo"], turn.Value) ||
				!stateEqual(storyJSON(saved["dshgoStateRuntime"]), turn.Runtime) || !stateEqual(own["stateEffects"], turn.StateEffects) {
				t.Fatal("shared state, rule effects or permissions differ", i, turn.Value)
			}
		}
		if !stateEqual(own["directorEventEffects"], turn.Effects) || !stateEqual(own["directorEventPackPendingConsumed"], turn.Consumed) {
			t.Fatal("literal actions or execution sources differ", i)
		}
		again := active.settleWithState(raw, proposals, "replay", p.session, saved[eventKey])
		if !again.valid || len(again.effects) > 0 || !stateEqual(again.runtime, turn.Ledger) || combined && !stateEqual(again.hostRuntime, turn.HostLedger) {
			t.Fatal("replayed consumed proposal", i)
		}
	}
	// The legacy importer does not attest a combined story and state.
	if packState && !withStory {
		migrateDartStateEvents(t, filepath.Join(dir, "dart"), archive, bindings, wantCargo[1])
	}
}
