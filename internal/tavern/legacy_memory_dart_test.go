package tavern

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestDartTavernDirectorMemory(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	dir := t.TempDir()
	old, upgraded := filepath.Join(dir, "old"), filepath.Join(dir, "upgraded")
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_director_memory.dart", old, upgraded)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Dart director memory: %v\n%s", err, output)
	}
	// Only the second database has an accepted, branch-bound remember fact.
	// The public Dart director saw three references after reopen.
	for _, tc := range []struct {
		source         string
		version, count int
	}{{old, 4, 2}, {upgraded, 18, 3}} {
		t.Run(filepath.Base(tc.source), func(t *testing.T) {
			before, err := snapshotDigest(tc.source)
			if err != nil {
				t.Fatal(err)
			}
			l := &Library{dir: t.TempDir()}
			t.Cleanup(l.Close)
			p, err := l.Preview(t.Context(), tc.source)
			if err != nil || p.Version != tc.version || p.DirectorMemories != tc.count || p.Chats != 1 {
				t.Fatal("unexpected legacy memory selection", err)
			}
			if err := l.Confirm(t.Context(), p.ID); err != nil {
				t.Fatal(err)
			}
			if after, err := snapshotDigest(tc.source); err != nil || before != after {
				t.Fatal("source changed during migration", err)
			}
			shelf, err := l.Shelf()
			if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
				t.Fatal("missing imported chat", err)
			}
			card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
			chat, err := l.Open(card, id)
			if err != nil {
				t.Fatal(err)
			}
			state, err := l.Director(card, id)
			if err != nil || state.MemoryCount != tc.count || state.MemoryEnabled {
				t.Fatal("migration granted access or changed the count", err)
			}
			path, _ := l.path(card, id)
			tree, err := readTree(path)
			if err != nil || tree[0].Memories == nil {
				t.Fatal("missing private memory", err)
			}
			m := tree[0].Memories
			if tc.source == upgraded {
				if len(m.Facts) != 1 || m.Facts[0].Source != tree.leaf() {
					t.Fatal("accepted fact lost its source")
				}
			} else if len(m.Facts) > 0 {
				t.Fatal("unexpected fact in older schema")
			}
			if m.BookID != "dshgo:memory:main" || len(m.Rows) != 2 || m.Rows[0].ID != "private-z" || m.Rows[1].ID != "private-a" {
				t.Fatal("Dart row order, identity or scope changed")
			}
			alias, ok := m.Rows[0].worldEntry(m.BookID)
			if !ok || !alias.Constant || !slices.Equal(alias.Key, []string{"signal"}) || alias.uid != "private-z" ||
				alias.Content != "private-body-Z" || string(alias.raw.values["unknown"]) != "[1,null]" {
				t.Fatal("missing legacy aliases or unknown fields")
			}
			native, ok := m.Rows[1].worldEntry(m.BookID)
			if !ok || native.Constant || !slices.Equal(native.Key, []string{"absent"}) || m.Rows[1].ExpiresAt != 4102444800000 {
				t.Fatal("native priority or expiry changed")
			}
			grant, err := l.SetDirectorMemory(card, id, true)
			if err != nil || !grant.MemoryEnabled || grant.MemoryCount != tc.count || grant.Enabled != state.Enabled {
				t.Fatal("independent grant unavailable", err)
			}
			if bytes.Contains(encoded([]any{p, shelf, chat, state, grant}), []byte("private-")) {
				t.Fatal("private memory escaped into a UI projection")
			}
			for _, export := range []func(string, string) ([]byte, error){l.Original, l.Export} {
				raw, err := export(card, id)
				if err != nil {
					t.Fatal(err)
				}
				checkDartMemoryExport(t, raw, tc.source == upgraded)
				clone, err := l.New(card, "", string(raw))
				if err != nil {
					t.Fatal(err)
				}
				if view, err := l.Director(card, clone.ID); err != nil || view.MemoryEnabled || view.MemoryCount != 0 {
					t.Fatal("portable history recreated a private memory or grant", err)
				}
			}
			if tc.source == upgraded {
				exerciseRemembered(t, l, card, id, tree.leaf())
			}
		})
	}
}

func checkDartMemoryExport(t *testing.T, raw []byte, upgraded bool) {
	t.Helper()
	// Dart's original inspection already contains the activated body and
	// issue IDs. Keep that history without exporting the private book.
	found := false
	for line := range bytes.SplitSeq(bytes.TrimSpace(raw), []byte("\n")) {
		row := storyJSON(line)
		own, _ := stateLookup(row, []string{"extra", "dshgo"})
		if extra, ok := own.(storyObject); ok {
			body, _ := stateLookup(extra, []string{"inspection", "worldInfo", "activated", "0", "content"})
			found = found || body == "private-body-Z"
			delete(extra, "inspection")
		}
		if bytes.Contains(encoded(row), []byte("private-")) {
			t.Fatal("memory outside the original inspection")
		}
	}
	if found != upgraded || bytes.Contains(raw, []byte("private-body-A")) || bytes.Contains(raw, []byte("private-branch-only")) {
		t.Fatal("lost original inspection or added private data")
	}
}
