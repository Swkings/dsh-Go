package tavern

import (
	"bytes"
	"os"
	"os/exec"
	"slices"
	"testing"
)

func TestDartTavernStateAudit(t *testing.T) {
	root := os.Getenv("DSH_DART_TAVERN")
	if root == "" {
		t.Skip("DSH_DART_TAVERN unset, Dart tavern not run")
	}
	source := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "dart", "run", "tool/wails_state_audit.dart", source)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "DART_SUPPRESS_ANALYTICS=true")
	if err := cmd.Run(); err != nil {
		t.Fatal("Dart audit fixture", err)
	}
	l := &Library{dir: t.TempDir()}
	defer l.Close()
	p, err := l.Preview(t.Context(), source)
	if err != nil || p.Chats != 1 {
		t.Fatal("unexpected audit preview", err)
	}
	if err := l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	shelf, err := l.Shelf()
	if err != nil || len(shelf) != 1 || len(shelf[0].Chats) != 1 {
		t.Fatal("missing imported chat", err)
	}
	card, id := shelf[0].Card.ID, shelf[0].Chats[0].ID
	runs, err := l.AgentRuns(card, id)
	if err != nil || bytes.Contains(encoded(runs), []byte("private-")) {
		t.Fatal("Dart audit exposed private data", err)
	}
	var tools, bad, rules, edits int
	for _, r := range runs {
		if r.Audit == nil {
			continue
		}
		list := r.Audit.Receipts
		switch r.Kind {
		case "state.tool":
			if !r.Committed {
				bad++
				if len(list) != 0 || !slices.Equal(r.Audit.Codes, []string{"invalid_arguments_json"}) {
					t.Fatal("bad sibling lost its wire issue")
				}
				continue
			}
			tools++
			if r.Accepted != 1 || r.Rejected != 1 || len(list) != 2 || !list[0].Accepted || list[0].Op != "add" ||
				!list[0].Changed || list[0].Clamps != 1 || !list[0].Conflict || list[1].Accepted || !slices.Equal(list[1].Codes, []string{"unknown_path"}) {
				t.Fatal("nested execution receipts were not projected in order")
			}
		case "state.rules":
			rules++
			if !r.Committed || len(list) != 2 || list[0].Status != "matched" || list[0].ActionAccepted == nil || !*list[0].ActionAccepted ||
				!list[0].ConsumedOnce || list[1].Op != "add" || !list[1].Changed {
				t.Fatal("lost once-only judgment or rule edit")
			}
		case "state.user":
			edits++
			if !r.Committed || len(list) != 2 || list[0].Actor != "user" || list[0].Op != "set" || list[1].Status != "once_skipped" {
				t.Fatal("missing user receipt or skipped rule")
			}
		default:
			t.Fatal("other records acquired state receipt details")
		}
	}
	if tools != 1 || bad != 1 || rules != 1 || edits != 1 {
		t.Fatal("missing or duplicate Dart operation groups")
	}
}
