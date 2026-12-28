package tavern

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDartTavernPackHistory(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	source, result := filepath.Join(dir, "dart"), filepath.Join(dir, "stories.json")
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_pack_history.dart", source, result)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Dart pack history: %v\n%s", err, output)
	}
	raw, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	var stories []struct{ EffectiveConfigID, CurrentActID, Fingerprint string }
	if err := json.Unmarshal(raw, &stories); err != nil || len(stories) != 2 ||
		stories[0].CurrentActID != "dock" || stories[1].CurrentActID != "sea" ||
		stories[0].EffectiveConfigID == stories[1].EffectiveConfigID {
		t.Fatal("expected two distinct Dart story adoptions", err)
	}
	check := func(enabled bool, resolved [2]bool) {
		t.Helper()
		l := &Library{dir: t.TempDir()}
		t.Cleanup(l.Close)
		preview, err := l.Preview(t.Context(), source)
		if err != nil || preview.Chats != 1 || preview.Packs != 2 || preview.EnabledBindings != 1 {
			t.Fatal("unexpected migration preview", err)
		}
		if err := l.ConfirmMigration(t.Context(), preview.ID, enabled); err != nil {
			t.Fatal(err)
		}
		shelf, err := l.Shelf()
		if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
			t.Fatal("expected one migrated chat", err)
		}
		card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
		nodes, err := l.Tree(card, id)
		if err != nil || len(nodes) != 3 || !nodes[1].Current || nodes[1].Parent != nodes[2].Parent {
			t.Fatal("lost the selected historical branch", err)
		}
		for i, want := range stories {
			if i > 0 {
				if _, err := l.Change(card, id, nodes[2].Node, "select", ""); err != nil {
					t.Fatal(err)
				}
			}
			view, err := l.Director(card, id)
			if err != nil {
				t.Fatal(err)
			}
			state := stateRead(t, l, card, id)
			story := view.Story
			if resolved[i] {
				if story["valid"] != true || story["initialized"] != true || story["historical"] != true ||
					story["fingerprint"] != want.Fingerprint || story["currentActId"] != want.CurrentActID ||
					!stateEqual(story["actTurns"], 1) {
					t.Fatal("lost adopted story", want.CurrentActID)
				}
				if !state.Legacy || !state.Writable || !stateEqual(state.Values, storyObject{"local": 7}) {
					t.Fatal("stateless adoption blocked local variables")
				}
			} else if story["unresolved"] != true || state.Writable {
				t.Fatal("unverified history borrowed a definition", want.CurrentActID)
			}
			portable, err := l.Export(card, id)
			if err != nil {
				t.Fatal(err)
			}
			path, err := parseTree(portable)
			if err != nil || storyJSON(path.storyState(path.leaf())[packConfigKey]) != want.EffectiveConfigID {
				t.Fatal("changed the portable configuration reference", err)
			}
			if _, ok := path.savedPackStory(path.leaf()); ok || path.acceptsPackStory(path.leaf()) {
				t.Fatal("a portable identifier alone authorized a historical story")
			}
			if bytes.Contains(portable, []byte("private-")) || bytes.Contains(encoded([]any{view, state}), []byte("private-")) {
				t.Fatal("private story or resource escaped the migrated tree")
			}
		}
	}

	// The old branch must work without enabling any current bindings. Even
	// enabling the matching version cannot repair a missing historical row.
	check(false, [2]bool{true, true})
	fixtureSQL(t, source, `UPDATE gameplay_effective_configs
		SET effective_definitions_json = json_set(effective_definitions_json, '$.effective.story.outline', 'private-changed')
		WHERE json_extract(effective_definitions_json, '$.effective.story.acts[0].id') = 'dock'`)
	check(true, [2]bool{false, true})
	fixtureSQL(t, source, `DELETE FROM gameplay_effective_configs
		WHERE json_extract(effective_definitions_json, '$.effective.story.acts[0].id') = 'sea'`)
	check(true, [2]bool{false, false})
}
