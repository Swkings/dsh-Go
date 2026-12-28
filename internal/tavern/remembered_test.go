package tavern

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"
)

// The Dart fixture contains an accepted fact keyed to "signal", alongside
// a chat-wide, pinned memory. Only the former is available without a plan.
func exerciseRemembered(t *testing.T, l *Library, card, id string, source int) {
	t.Helper()
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		n := 0
		for _, entry := range in.Catalog {
			if entry.Reference.Kind == "memory" {
				n++
			}
		}
		if n != 3 || bytes.Contains(encoded(in), []byte("private-branch-only")) {
			t.Error("unexpected catalog or exposed fact")
		}
		directorSuccess(w, "notes")
	})
	if s, err := l.RunDirector(t.Context(), card, id, helper); err != nil || s.Failure != "" || s.Stale {
		t.Fatal("director lost the branch", err)
	}
	seen := make(chan bool, 1)
	main := directorMain(t, func(w http.ResponseWriter, messages []Message) {
		body := encoded(messages)
		if bytes.Contains(body, []byte("private-body-Z")) {
			t.Error("legacy book active without plan")
		}
		seen <- bytes.Contains(body, []byte("private-branch-only"))
		io.WriteString(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":"stop"}]}`)
	})
	for _, allow := range []bool{false, true} {
		if _, err := l.SetDirectorMemory(card, id, allow); err != nil {
			t.Fatal(err)
		}
		if _, err := l.Generate(t.Context(), card, id, "signal", main, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		if <-seen != allow {
			t.Fatal("ordinary prompt diverged from consent")
		}
	}
	if _, err := l.Regenerate(t.Context(), card, id, source, main, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if <-seen {
		t.Fatal("regeneration used the discarded answer's fact")
	}
	if s, err := l.Director(card, id); err != nil || s.MemoryCount != 2 || !s.MemoryEnabled {
		t.Fatal("other branch inherited the fact", err)
	}
	if _, err := l.Change(card, id, source, "select", ""); err != nil {
		t.Fatal(err)
	}
	if s, err := l.Director(card, id); err != nil || s.MemoryCount != 3 {
		t.Fatal("returning to source lost the fact", err)
	}
	if _, err := l.ContinueReply(t.Context(), card, id, source, main, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if !<-seen {
		t.Fatal("continuation lost its source before commit")
	}
	if s, err := l.Director(card, id); err != nil || s.MemoryCount != 2 || !s.MemoryEnabled {
		t.Fatal("continuation kept a changed source", err)
	}
}

func TestRememberedSourceAndBranch(t *testing.T) {
	source := legacyGroupFixture(t)
	fixtureSQL(t, source, `
 INSERT INTO memories(id,chat_id,entry_json,origin,origin_proposal_id,origin_logical_turn_id,
 origin_receipt_id,source_node_id,source_live_node_id,source_seq,source_epoch,source_content_version,source_validity)
 SELECT x.id,'group','{"content":"note","key":["fact"]}','remember',x.id,'turn','receipt',n.id,n.id,
 n.seq+(x.id='seq'),n.source_epoch+(x.id='epoch'),n.content_version+(x.id='version'),
 CASE WHEN x.id='removed' THEN 'orphaned' WHEN x.id='edited' THEN 'invalidated' ELSE 'bound' END
 FROM nodes n CROSS JOIN (SELECT 'fact' id UNION ALL SELECT 'seq' UNION ALL SELECT 'version'
 UNION ALL SELECT 'epoch' UNION ALL SELECT 'edited' UNION ALL SELECT 'removed') x WHERE n.id='left';`)
	for _, op := range []string{"edit", "delete", "undo"} {
		t.Run(op, func(t *testing.T) {
			l, card, id, nodes := migrateStory(t, source, "group")
			t.Cleanup(l.Close)
			m := nodes[0].Memories
			if m == nil || len(m.Facts) != 1 || m.Facts[0].ID != "fact" || nodes.memoryCount(0) != 0 {
				t.Fatal("source token mismatch or fact on wrong branch")
			}
			if _, err := l.SetDirectorMemory(card, id, true); !errors.Is(err, errDirectorMemoryUnavailable) {
				t.Fatal("granted on wrong branch", err)
			}
			target := m.Facts[0].Source
			if _, err := l.Change(card, id, target, "select", ""); err != nil {
				t.Fatal(err)
			}
			if s, err := l.SetDirectorMemory(card, id, true); err != nil || s.MemoryCount != 1 {
				t.Fatal("grant on right branch", err)
			}
			if _, err := l.Change(card, id, target, "name", "renamed"); err != nil {
				t.Fatal(err)
			}
			path, _ := l.path(card, id)
			loaded, err := readTree(path)
			if err != nil {
				t.Fatal(err)
			}
			const name = "dshgo:remember:group"
			books := loaded.withRemembered([]worldBook{{id: name}}, target, 0)
			if len(books) != 2 || books[1].id != name+":1" || books[1].Name != "Remembered facts" || books[1].Entries[0].Position != 0 {
				t.Fatal("remembered book identity or position")
			}
			loaded[target].ProtectedState = true
			if len(loaded.withRemembered(nil, target, 0)) != 0 {
				t.Fatal("protected branch received fact")
			}
			switch op {
			case "edit":
				_, err = l.Change(card, id, target, "edit", nodes[target].text("mes"))
			case "delete":
				_, err = l.DeleteMessage(card, id, target)
			case "undo":
				batch, e := l.DeleteFrom(card, id, nodes[target].Parent)
				if e != nil {
					t.Fatal(e)
				}
				_, err = l.UndoDeleteFrom(card, id, batch.Token)
			}
			if err != nil {
				t.Fatal(err)
			}
			after, err := readTree(path)
			if err != nil || len(after[0].Memories.Facts) != 0 || after[0].Memories.Revision != 2 {
				t.Fatal("fact or plan revived after mutation", err)
			}
			if s, err := l.SetDirectorMemory(card, id, false); err != nil || s.MemoryEnabled {
				t.Fatal("cannot revoke on empty path", err)
			}
		})
	}
}
