package tavern

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Dart creates the SQLite source with a committed event. Go runs the same
// card on a sibling. Both branches travel back through the public importer.
func TestDartTavernEvents(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	db := filepath.Join(dir, "dart")
	var dart struct {
		Seed, Selected, Sibling, Continued storyObject
		Delivered                          int
	}
	run := func(name string, data []byte) {
		t.Helper()
		input := filepath.Join(dir, name)
		if err := os.WriteFile(input, data, 0600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_events.dart", db, input, input+".out")
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Dart %s: %v\n%s", name, err, output)
		}
		raw, err := os.ReadFile(input + ".out")
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &dart); err != nil {
			t.Fatal(err)
		}
	}
	run("card.json", []byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":`+eventCardJSON()+`}`))
	l := &Library{dir: filepath.Join(dir, "go")}
	t.Cleanup(l.Close)
	preview, err := l.Preview(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	shelf, err := l.Shelf()
	if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
		t.Fatal("expected one migrated chat", err)
	}
	card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	data, _, err := l.directorCard(path)
	if err != nil {
		t.Fatal(err)
	}
	read := func() storyObject {
		t.Helper()
		tr, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		view := stateRead(t, l, card, id)
		ledger, ok := storyJSON(tr.storyState(view.NodeID)[eventKey]).(storyObject)
		if !ok || eventRuntimeIssue(ledger) != nil {
			t.Fatal("missing or invalid ledger")
		}
		var extra struct {
			DSHGo struct{ DirectorEventEffects, DirectorEventPendingConsumed []any }
		}
		if err := json.Unmarshal(tr[view.NodeID].Row["extra"], &extra); err != nil {
			t.Fatal(err)
		}
		return storyObject{
			"values": view.Values, "fingerprint": cardEvents(data).fingerprint,
			"consumed": ledger["consumed"], "firedHandlers": ledger["firedHandlers"], "pendingPrompts": ledger["pendingPrompts"],
			"effects": append([]any{}, extra.DSHGo.DirectorEventEffects...), "pendingConsumed": append([]any{}, extra.DSHGo.DirectorEventPendingConsumed...),
		}
	}
	check := func(step string, got, want storyObject) {
		t.Helper()
		for key, expected := range want {
			if !stateEqual(got[key], expected) {
				t.Fatalf("%s: %s differs", step, key)
			}
		}
	}
	check("Dart settlement", dart.Seed, storyObject{"values": storyObject{"day": 3}, "firedHandlers": []any{"private-rules"}})
	check("SQLite migration", read(), dart.Seed)
	seed := stateRead(t, l, card, id).NodeID
	if _, err := l.Change(card, id, seed, "branch", "independent sibling"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.SetDirector(card, id, true, 1000); err != nil {
		t.Fatal(err)
	}
	send := func() {
		t.Helper()
		planCardEvent(t, l, card, id)
		if _, err := l.Generate(t.Context(), card, id, "sail", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	send()
	selected := read()
	check("independent Go settlement", selected, storyObject{"values": storyObject{"day": 3}, "firedHandlers": []any{"private-rules"}})
	for _, branch := range []storyObject{dart.Seed, selected} {
		if len(branch["consumed"].([]any)) != 2 || len(branch["pendingPrompts"].([]any)) != 1 || len(branch["effects"].([]any)) != 3 {
			t.Fatal("expected two handler receipts, one prompt and three effects per branch")
		}
	}
	if stateEqual(selected["consumed"], dart.Seed["consumed"]) {
		t.Fatal("sibling reused the original proposal")
	}
	raw, err := l.Export(card, id)
	if err != nil {
		t.Fatal(err)
	}
	run("go.jsonl", raw)
	check("public JSONL import", dart.Selected, selected)
	check("original sibling", dart.Sibling, dart.Seed)

	// A fresh proposal must deliver the imported literal exactly once. The
	// once handler cannot run again and the day guard no longer matches.
	send()
	check("continued in both engines", read(), dart.Continued)
	checkDelivery := func(step string, before, after storyObject) {
		t.Helper()
		prompt := before["pendingPrompts"].([]any)[0].(storyObject)
		check(step, after, storyObject{
			"values": storyObject{"day": 4}, "consumed": before["consumed"], "firedHandlers": before["firedHandlers"],
			"pendingPrompts": []any{}, "effects": []any{}, "pendingConsumed": []any{prompt["id"]},
		})
	}
	checkDelivery("Dart confirmed Go prompt", selected, dart.Continued)
	if dart.Delivered != 1 {
		t.Fatal("literal prompt deliveries", dart.Delivered)
	}
	if _, err := l.Change(card, id, seed, "select", ""); err != nil {
		t.Fatal(err)
	}
	check("Go restored original branch", read(), dart.Seed)
	send()
	checkDelivery("Go confirmed Dart prompt", dart.Seed, read())
}
