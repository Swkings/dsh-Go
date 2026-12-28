package tavern

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Migrate the original engine's closed SQLite store, then take Go's JSONL
// back through Dart's public chat importer before exercising the once rule again.
func TestDartTavernState(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "dart")
	var dart struct {
		Initial, Reopened         StateSnapshot
		Seed, Continued, Repeated StateEdit
	}
	run := func(name string, data []byte) {
		t.Helper()
		input := filepath.Join(dir, name)
		if err := os.WriteFile(input, data, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_state.dart", db, input, input+".out")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Dart %s: %v\n%s", name, err, output)
		}
		raw, err := os.ReadFile(input + ".out")
		if err != nil {
			t.Fatal(err)
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&dart); err != nil {
			t.Fatal(err)
		}
	}
	run("card.json", []byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":`+counterCard+`}`))
	l := &Library{dir: filepath.Join(dir, "go")}
	t.Cleanup(l.Close)
	preview, err := l.Preview(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	shelf, err := l.Shelf()
	if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
		t.Fatal("expected one migrated chat", err)
	}
	card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
	check := func(step string, got, want StateEdit) {
		t.Helper()
		// Node identities and write guards are local to the Go library.
		if !got.Snapshot.Writable || !got.Snapshot.CanAutomate {
			t.Fatal(step, "unwritable state", got.Snapshot.Issues)
		}
		got.Snapshot.NodeID, got.Snapshot.Revision = 0, ""
		got.Snapshot.Writable, got.Snapshot.CanAutomate = false, false
		if !stateEqual(storyJSON([]byte(got.Snapshot.ValueJSON)), want.Snapshot.Values) {
			t.Fatal(step, "editor value differs from Dart", got.Snapshot.ValueJSON)
		}
		got.Snapshot.ValueJSON = ""
		if !stateEqual(storyJSON(encoded(got)), storyJSON(encoded(want))) {
			t.Fatalf("%s\nGo: %s\nDart: %s", step, encoded(got), encoded(want))
		}
	}
	edit := func(chat, value string) StateEdit {
		t.Helper()
		v := stateRead(t, l, card, chat)
		result, err := l.SetStateValue(card, chat, v.Revision, "/count", value)
		if err != nil || !result.Applied || !result.Changed {
			t.Fatal(value, result.Issues, err)
		}
		return result
	}
	fresh, err := l.New(card, "", "")
	if err != nil {
		t.Fatal(err)
	}
	check("greeting", StateEdit{Snapshot: stateRead(t, l, card, fresh.ID)}, StateEdit{Snapshot: dart.Initial})
	check("first edit", edit(fresh.ID, "1"), dart.Seed)
	check("migration", StateEdit{Snapshot: stateRead(t, l, card, id)}, StateEdit{Snapshot: dart.Seed.Snapshot})
	next := edit(id, "999")
	raw, err := l.Export(card, id)
	if err != nil {
		t.Fatal(err)
	}
	run("go.jsonl", raw)
	check("Dart readback", StateEdit{Snapshot: next.Snapshot}, StateEdit{Snapshot: dart.Reopened})
	// The independent edits allocate different invocation IDs. The readback
	// above compares the exact IDs from the exported Go message.
	if len(next.Snapshot.Effects) != 2 || len(dart.Continued.Snapshot.Effects) != 2 {
		t.Fatal("missing notice or prompt")
	}
	for i, effect := range dart.Continued.Snapshot.Effects {
		effect["invocationId"] = next.Snapshot.Effects[i]["invocationId"]
		effect["effectId"] = next.Snapshot.Effects[i]["effectId"]
	}
	check("clamp, derive and fire", next, dart.Continued)
	check("once", edit(id, "7"), dart.Repeated)
}
