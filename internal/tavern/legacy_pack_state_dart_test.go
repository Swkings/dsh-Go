package tavern

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDartTavernPackStateHistory(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	result := filepath.Join(dir, "states.json")
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_pack_state_history.dart", dir, result)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Dart state history: %v\n%s", err, output)
	}
	raw, err := os.ReadFile(result)
	if err != nil {
		t.Fatal(err)
	}
	var states map[string]struct {
		ID         string
		Values     map[string]int
		Inspection json.RawMessage
	}
	if err = json.Unmarshal(raw, &states); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"global", "character", "chat", "reply"} {
		t.Run(name, func(t *testing.T) {
			want := states[name]
			if want.ID == "" || want.Values["n"] != 7 {
				t.Fatal("Dart failed to adopt the saved edit")
			}
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			preview, err := l.Preview(t.Context(), filepath.Join(dir, name))
			if err != nil || preview.Chats != 1 || preview.Bindings != 1 || preview.EnabledBindings != 1 {
				t.Fatal("unexpected Dart migration preview", err)
			}
			enabled := name == "chat" || name == "reply"
			if err = l.ConfirmMigration(t.Context(), preview.ID, enabled); err != nil {
				t.Fatal(err)
			}
			shelf, err := l.Shelf()
			if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
				t.Fatal("lost the migrated chat", err)
			}
			card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
			v := stateRead(t, l, card, id)
			if v.Legacy || !v.Initialized || !stateEqual(v.Values, storyObject{"n": want.Values["n"]}) || v.Writable != enabled || v.CanAutomate != enabled {
				t.Fatal("lost or incorrectly admitted the Dart state")
			}
			marker := []byte("private-schema-note")
			chat, err := l.Open(card, id)
			if err != nil || bytes.Contains(encoded([]any{chat, v}), marker) {
				t.Fatal("raw inspection or state declaration reached the UI", err)
			}
			portable, err := l.Export(card, id)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := parseTree(portable)
			if err != nil || storyJSON(doc.storyState(doc.leaf())[packConfigKey]) != want.ID {
				t.Fatal("Dart configuration reference changed", err)
			}
			if _, ok := doc.savedPackState(doc.leaf()); ok {
				t.Fatal("portable reference admitted without the old database")
			}
			// Dart preserves the original inspection, including the exact model
			// request. No additional copy of the private schema may travel.
			extra, _ := storyJSON(doc[doc.leaf()].Row["extra"]).(storyObject)
			own, _ := extra["dshgo"].(storyObject)
			if (name == "reply") != bytes.Contains(want.Inspection, marker) ||
				!stateEqual(own["inspection"], storyJSON(want.Inspection)) ||
				bytes.Count(portable, marker) != bytes.Count(want.Inspection, marker) {
				t.Fatal("lost the original inspection or exported extra private schema")
			}
			if !enabled {
				if _, err := l.SetStateValue(card, id, v.Revision, "/n", "9"); err != errStateProtected {
					t.Fatal("disabled migration admitted a state write", err)
				}
				target := PackTarget{Kind: name}
				if name == "character" {
					target.CardID = card
				}
				scope, err := l.Bindings(target)
				if err != nil || len(scope.Bindings) != 1 || scope.Bindings[0].Enabled {
					t.Fatal("unexpected active binding", err)
				}
				on := true
				editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: scope.Bindings[0].BindingID, Enabled: &on})
				v = stateRead(t, l, card, id)
			}
			edit, err := l.SetStateValue(card, id, v.Revision, "/n", "8")
			if err != nil || !edit.Applied || !stateEqual(edit.Snapshot.Values, storyObject{"n": 8}) {
				t.Fatal("matching activation did not permit the local edit", err)
			}
			path, err := l.path(card, id)
			if err != nil {
				t.Fatal(err)
			}
			doc, err = readTree(path)
			if err != nil {
				t.Fatal(err)
			}
			if cfg, ok := doc.savedPackState(doc.leaf()); !ok || cfg == nil || cfg.id == want.ID {
				t.Fatal("did not adopt a native state snapshot")
			}
		})
	}
}
