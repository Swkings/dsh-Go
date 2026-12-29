package tavern

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Both registries produce a real bind in Dart. Neither a portable ledger
// nor migration of that database grants the Go director a release.
func TestDartTavernSecretHistory(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	work := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_secret_history.dart", work)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if err := cmd.Run(); err != nil {
		t.Fatal("Dart secret history fixture", err)
	}
	for _, tc := range []struct {
		name, source string
		enable       bool
	}{
		{"card", "card", false}, {"disabled", "pack", false}, {"enabled", "pack", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := filepath.Join(work, tc.source)
			before, err := snapshotDigest(source)
			if err != nil {
				t.Fatal(err)
			}
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			p, err := l.Preview(t.Context(), source)
			if err != nil || p.Chats != 1 || bytes.Contains(encoded(p), []byte("private-")) {
				t.Fatal("unexpected preview", err)
			}
			if err := l.ConfirmMigration(t.Context(), p.ID, tc.enable); err != nil {
				t.Fatal(err)
			}
			if after, err := snapshotDigest(source); err != nil || before != after {
				t.Fatal("source changed", err)
			}
			shelf, err := l.Shelf()
			if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
				t.Fatal("missing imported chat", err)
			}
			card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
			declared := tc.source == "card" || tc.enable
			checkSecretHistory(t, l, card, id, declared)
			path, _ := l.path(card, id)
			doc, err := readTree(path)
			if err != nil || doc[doc.leaf()].SecretHistory != nil || doc[doc.leaf()].macroState()["dshgoSecretRuntime"] == nil {
				t.Fatal("Dart portable override lost priority", err)
			}
			if data, err := l.Export(card, id); err != nil || !bytes.Contains(data, []byte("dshgoSecretRuntime")) || bytes.Contains(data, []byte("SecretHistory")) {
				t.Fatal("portable history no longer round-trips", err)
			}
			portable, err := os.ReadFile(source + ".jsonl")
			if err != nil {
				t.Fatal(err)
			}
			imported, err := l.New(card, "Guest", string(portable))
			if err != nil {
				t.Fatal(err)
			}
			checkSecretHistory(t, l, card, imported.ID, declared)
			// Dart commits on the source anchor during the next send.
			deleted, err := l.DeleteFrom(card, id, doc[doc.leaf()].Parent)
			if err != nil {
				t.Fatal(err)
			}
			if prior, err := l.Director(card, id); err != nil || prior.Secrets["history"] == true {
				t.Fatal("earlier turn inherited a later binding", err)
			}
			if _, err := l.UndoDeleteFrom(card, id, deleted.Token); err != nil {
				t.Fatal(err)
			}
			checkSecretHistory(t, l, card, id, declared)
		})
	}
}
