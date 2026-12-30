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
		Values     storyObject
		Inspection json.RawMessage
		Global     []byte
	}
	if err = json.Unmarshal(raw, &states); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name          string
		count, active int
		enable        bool
	}{
		{"global", 1, 0, false},
		{"character", 1, 0, false},
		{"chat", 1, 0, true},
		{"reply", 1, 0, true},
		{"disabledFirst", 2, 1, false},
		{"disabledLast", 2, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name, enabled := tc.name, tc.enable
			want := states[name]
			if want.ID == "" || !stateEqual(want.Values["n"], 7) {
				t.Fatal("Dart failed to adopt the saved edit")
			}
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			preview, err := l.Preview(t.Context(), filepath.Join(dir, name))
			if err != nil || preview.Chats != 1 || preview.Bindings != tc.count || preview.EnabledBindings != 1 {
				t.Fatal("unexpected Dart migration preview", err)
			}
			if err = l.ConfirmMigration(t.Context(), preview.ID, enabled); err != nil {
				t.Fatal(err)
			}
			shelf, err := l.Shelf()
			if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
				t.Fatal("lost the migrated chat", err)
			}
			card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
			v := stateRead(t, l, card, id)
			if v.Legacy || !v.Initialized || !stateEqual(v.Values, want.Values) || v.Writable != enabled || v.CanAutomate != enabled {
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
				target := PackTarget{Kind: "global"}
				if name != "global" {
					target = PackTarget{Kind: "character", CardID: card}
				}
				scope, err := l.Bindings(target)
				if err != nil || len(scope.Bindings) != tc.count || scope.Bindings[tc.active].Enabled {
					t.Fatal("unexpected active binding", err)
				}
				on := true
				editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: scope.Bindings[tc.active].BindingID, Enabled: &on})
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
	t.Run("mixed", func(t *testing.T) {
		want := states["mixed"]
		if want.ID == "" || !stateEqual(want.Values, storyObject{"n": 7, "score": 15, "route": "sea"}) {
			t.Fatal("Dart did not fire the four same-name rules")
		}
		l := &Library{dir: t.TempDir()}
		t.Cleanup(l.Close)
		global, err := l.ImportPack(t.Context(), want.Global)
		if err != nil {
			t.Fatal(err)
		}
		preview, err := l.Preview(t.Context(), filepath.Join(dir, "mixed"))
		if err != nil || preview.EnabledBindings != 3 || preview.Bindings != 3 {
			t.Fatal("unexpected composition", err)
		}
		if err = l.Confirm(t.Context(), preview.ID); err != nil {
			t.Fatal(err)
		}
		shelf, err := l.Shelf()
		if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
			t.Fatal("lost the history", err)
		}
		card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
		path, err := l.path(card, id)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		cfg, ok := doc.savedPackState(doc.leaf())
		if !ok || cfg == nil || cfg.id != want.ID || len(cfg.composition.rules) != 4 ||
			cfg.snapshot.Bindings[0].InstalledPackID != global.Version.Ref.InstalledPackID {
			t.Fatal("lost source identities or remapped ledger")
		}
		portable, err := l.Export(card, id)
		if err != nil || bytes.Contains(portable, []byte(cfg.snapshot.LegacyCheck)) {
			t.Fatal("exported local authority", err)
		}
		copy, err := parseTree(portable)
		if err != nil {
			t.Fatal(err)
		}
		if _, trusted := copy.savedPackState(copy.leaf()); trusted {
			t.Fatal("portable reference trusted")
		}
		for _, target := range []PackTarget{{Kind: "global"}, {Kind: "character", CardID: card}, {Kind: "chat", CardID: card, ChatID: id}} {
			v := stateRead(t, l, card, id)
			if v.Writable || v.CanAutomate || !stateEqual(v.Values, want.Values) || len(v.Effects) > 0 || bytes.Contains(encoded(v), []byte("private-notice")) {
				t.Fatal("partial activation admitted or exposed private effects", target.Kind)
			}
			if _, err = l.SetStateValue(card, id, v.Revision, "/n", "8"); err != errStateProtected {
				t.Fatal("partial adoption", err)
			}
			scope, err := l.Bindings(target)
			if err != nil || len(scope.Bindings) != 1 || scope.Bindings[0].Enabled {
				t.Fatal("imported activation", err)
			}
			on := true
			editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: scope.Bindings[0].BindingID, Enabled: &on})
		}
		v := stateRead(t, l, card, id)
		if !v.Writable || !v.CanAutomate || len(v.Effects) > 0 {
			t.Fatal("matching sources not admitted")
		}
		edit, err := l.SetStateValue(card, id, v.Revision, "/n", "8")
		if err != nil || !edit.Applied || len(edit.Snapshot.Effects) != 0 ||
			!stateEqual(edit.Snapshot.Values, storyObject{"n": 8, "score": 15, "route": "sea"}) {
			t.Fatal("once record lost on adoption", err)
		}
	})
}
