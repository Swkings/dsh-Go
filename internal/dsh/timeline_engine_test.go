package dsh

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestTimelineEngineDisabled(t *testing.T) {
	base, token := testengine.Start(t)
	c, err := Login(t.Context(), base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id, err := c.Create(t.Context(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.EditTimeline(t.Context(), id, TimelineEdit{Action: "priority", Tree: "missing", Task: "a"})
	if err != nil || got != nil {
		t.Fatal("disabled Timeline plugin did not report an absent channel", err)
	}
}

// Exercise the bundled plugin with a new, unstarted session. Neither a
// continuation nor a session prompt is sent, so no model is needed.
func TestTimelineEngine(t *testing.T) {
	patch, err := filepath.Abs(filepath.Join(os.Getenv("DSH_PREFIX"), "node_modules", "@deepseek-ai", "dsh-timeline", "cordis.patch.yml"))
	if err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	session, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	edit := func(e TimelineEdit) *TimelineResult {
		t.Helper()
		got, err := c.EditTimeline(ctx, session, e)
		if err != nil || got == nil || got.Action != e.Action {
			t.Fatal("Timeline edit failed", e.Action, err)
		}
		return got
	}
	checkpoint := TimelineEdit{Action: "import", ID: uuid(),
		Content: `{"format":"dsh-timeline-tree","version":1,"title":"计划","tasks":[{"id":"a","title":"第一步"},{"id":"b","title":"第二步","status":"paused"}]}`}
	imported := edit(checkpoint)
	if imported.Tree == "" || imported.Notified || imported.Reused {
		t.Fatal("unexpected initial import")
	}
	checkpoint.ID = uuid()
	if again := edit(checkpoint); !again.Reused || again.Tree != imported.Tree {
		t.Fatal("checkpoint duplicated")
	}
	tree := imported.Tree
	for _, priority := range []string{"P2", ""} {
		edit(TimelineEdit{Action: "priority", Tree: tree, Task: "a", Priority: priority})
	}
	task := TimelineTarget{Kind: "task", Tree: tree, Task: "a"}
	note := edit(TimelineEdit{Action: "annotate", ID: uuid(), Target: task, Text: " 讨论\n"})
	if note.Annotation.Target != task || note.Annotation.Text != "讨论" || obj(note.Context)["taskTitle"] != "第一步" {
		t.Fatal("incorrect discussion context")
	}
	for _, step := range []struct{ task, intent, delivery string }{{"a", "pause", "unknown"}, {"b", "resume", "accepted"}} {
		task.Task = step.task
		request := TimelineEdit{Action: "control", ID: uuid(), Target: task, Intent: step.intent, Text: step.intent}
		saved := edit(request)
		if !saved.Dispatch || saved.Annotation.Control.Delivery != "sending" || saved.Annotation.Control.Outcome != nil {
			t.Fatal("request confused with completed work")
		}
		edit(TimelineEdit{Action: "delivery", ID: request.ID, Delivery: step.delivery})
		same := edit(request)
		if same.Dispatch || same.Annotation.Control.Delivery != step.delivery {
			t.Fatal("control delivery not preserved")
		}
		request.ID = uuid()
		if pending := edit(request); pending.Dispatch || pending.Annotation.ID != saved.Annotation.ID {
			t.Fatal("pending request authorized a duplicate dispatch")
		}
	}
	draft := true
	removed := edit(TimelineEdit{Action: "remove", Tree: tree, Draft: &draft})
	if !removed.Removed || removed.Notified || !removed.Draft {
		t.Fatal("unexpected draft removal")
	}
	_, err = c.EditTimeline(ctx, session, TimelineEdit{Action: "priority", Tree: tree, Task: "a", Priority: "P1"})
	if refusal, ok := errors.AsType[*RemoteError](err); !ok || refusal.Code != "timeline/request-failed" || refusal.Message != "" {
		t.Fatal("removed tree accepted an edit or returned diagnostics")
	}
}
