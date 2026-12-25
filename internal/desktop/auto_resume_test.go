package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Enable the official optional plugin on an isolated JSON store. A dangling
// marker exercises resume -> session/not-found without starting an agent.
func TestAutoResumeEngine(t *testing.T) {
	dir := t.TempDir()
	patch := filepath.Join(dir, "recovery.yml")
	config := fmt.Sprintf(`- id: storage-json
  config:
    root: %q
- insert:
    - id: session-auto-resume
      name: '@deepseek-ai/dsh-session-auto-resume'
      config:
        selectionLimit: 1
`, dir)
	if err := os.WriteFile(patch, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	state := `{"unit":{"name":"session_auto_resume","version":1},"global":{"settled":false},
	"tables":{"running":{"gone":{"title":"Missing session"},"unselected":{}},
	"runs":{"old":{"startedAt":123456789,"items":[{"sessionId":"restored","status":"resumed","errorCode":"SESSION_AUTO_RESUME_UNFLUSHED","error":"private diagnostic"}]}}}}`
	if err := os.WriteFile(filepath.Join(dir, "session_auto_resume.json"), []byte(state), 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	events := make(chan map[string]any, 12)
	s := New(func(key string, data any) {
		if key == "auto-resume:window" {
			events <- data.(map[string]any)
		}
	})
	defer s.Disconnect()
	connect := func() {
		t.Helper()
		if _, err := s.Connect(ctx, base+"/?token="+token); err != nil {
			t.Fatal("DSH login failed")
		}
		if err := s.WatchAutoResume("window"); err != nil {
			t.Fatal(err)
		}
	}
	next := func() (*dsh.AutoResumeView, string) {
		t.Helper()
		select {
		case e := <-events:
			view, _ := e["view"].(*dsh.AutoResumeView)
			if view == nil {
				t.Fatalf("missing recovery view, done=%v error=%v", e["done"], e["error"])
			}
			return view, e["revision"].(string)
		case <-ctx.Done():
			t.Fatal("timed out waiting for recovery view")
			return nil, ""
		}
	}
	connect()
	view, stale := next()
	if view.PreviousRun != "unsettled" || view.SelectionLimit != 1 || len(view.Items) != 2 || view.Items[0].Status != "awaiting-decision" ||
		len(view.EarlierRuns) != 1 || view.EarlierRuns[0].StartedAt != 123456789 || view.EarlierRuns[0].Items[0].ErrorCode != "SESSION_AUTO_RESUME_UNFLUSHED" {
		t.Fatal("unexpected startup recovery report")
	}
	connect()
	_, revision := next()
	choice := dsh.AutoResumeDecision{Resume: []string{"gone"}, Dismiss: []string{"unselected"}, Acknowledge: []string{"old"}}
	if err := s.DecideAutoResume(ctx, "window", stale, choice); err == nil {
		t.Fatal("decision from a previous connection was accepted")
	}
	if err := s.DecideAutoResume(ctx, "window", revision, dsh.AutoResumeDecision{Resume: []string{"gone", "unselected"}}); err == nil {
		t.Fatal("exceeded selectionLimit")
	}
	if err := s.DecideAutoResume(ctx, "window", revision, choice); err != nil {
		t.Fatal(err)
	}
	if err := s.DecideAutoResume(ctx, "window", revision, choice); err == nil {
		t.Fatal("replayed a consumed decision")
	}
	for {
		updated, _ := next()
		if len(updated.EarlierRuns) != 0 {
			t.Fatal("earlier report was not acknowledged")
		}
		if len(updated.Items) == 0 {
			break
		}
		if len(updated.Items) != 1 || updated.Items[0].SessionID != "gone" || updated.Items[0].Status != "resuming" && updated.Items[0].Status != "queued" {
			t.Fatal("unexpected restore progress")
		}
	}
	s.UnwatchAutoResume("window")
	if err := s.DecideAutoResume(ctx, "window", revision, choice); err == nil {
		t.Fatal("detached subscription remained writable")
	}
}

// The distributed profile has no recovery plugin. Its exact endpoint refusal
// should leave the sidebar quiet without suppressing genuine read failures.
func TestAutoResumeDefaultEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	events := make(chan map[string]any, 1)
	s := New(func(_ string, data any) { events <- data.(map[string]any) })
	defer s.Disconnect()
	if _, err := s.Connect(ctx, base+"/?token="+token); err != nil {
		t.Fatal("DSH login failed")
	}
	if err := s.WatchAutoResume("disabled"); err != nil {
		t.Fatal(err)
	}
	select {
	case e := <-events:
		if e["done"] != true || e["error"] != false {
			t.Fatalf("expected absent optional endpoint, done=%v error=%v", e["done"], e["error"])
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for optional endpoint reply")
	}
}
