package dsh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestSessionSkillSummary(t *testing.T) {
	c := profileClient(t, func(method string, args object) object {
		if method != "skills/list" || obj(args["request"])["sessionId"] != "source" {
			t.Fatal("wrong skill owner")
		}
		return object{"ok": true, "value": object{"skills": []any{
			object{"name": "z", "description": "visible", "path": "test.md", "whenToUse": "later", "body": "hidden"},
			object{"name": "also-local", "modelInvocable": false, "description": "token: fixture", "whenToUse": "password=fixture"},
			object{"name": "missing /other"}, object{"name": "//path"}, object{"name": ""},
		}}}
	})
	items, err := c.sessionSkills(t.Context(), "source")
	if err != nil || len(items) != 2 || items[0].ModelInvocable || !items[1].ModelInvocable || items[1].Name != "z" || items[1].WhenToUse != "later" || items[1].Path != "test.md" {
		t.Fatal("invalid catalog", err)
	}
	raw, _ := json.Marshal(items)
	if strings.Contains(string(raw), "hidden") || strings.Contains(string(raw), "fixture") {
		t.Fatal("private fields escaped the summary")
	}
}

func TestSessionSkillEvents(t *testing.T) {
	ctx := t.Context()
	sub := &subscription{skills: true, session: "source", ctx: ctx, queue: make(chan delivery, 1)}
	m := &mux{streams: map[string]*subscription{"catalog": sub}, pending: map[string]pendingRequest{}}
	send := func(event string, args ...any) {
		m.hostEvent(ctx, object{"type": "emit", "event": event, "args": args})
	}
	send("api-session/status", "source", true)
	send("agent-preset/selected", "other", "new")
	m.hostEvent(ctx, object{"type": "waterfall", "event": "approval/request", "eventId": "a", "agentId": "source"})
	if len(sub.queue) != 0 {
		t.Fatal("unrelated event reached skills")
	}
	for _, event := range []string{"commands/change", "skills/change", "plugin-manager/changed", "agent-preset/selected"} {
		for range 3 {
			send(event, "source", "private")
		}
		if len(sub.queue) != 1 || (<-sub.queue).host != nil {
			t.Fatal("expected one payload-free refresh", event)
		}
	}
}

func TestSessionSkillEngine(t *testing.T) {
	base, token := testengine.Start(t)
	c, err := Login(t.Context(), base, token)
	if err != nil {
		t.Fatal("cannot connect to isolated engine")
	}
	defer c.Close()
	root := t.TempDir()
	// Skill discovery stops at the nearest repository boundary.
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".dsh", "skills")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const name = "original-local"
	path := filepath.Join(dir, name+".md")
	data := "---\nname: " + name + "\ndescription: Test only\ndisable-model-invocation: true\n---\nStatic fixture.\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 12*time.Second)
	defer stop()
	id, err := c.CreateWithPreset(ctx, root, "", "standard")
	if err != nil {
		t.Fatal("new isolated conversation failed")
	}
	catalogs := make(chan []skillInfo, 8)
	done := make(chan error, 1)
	go func() { done <- c.WatchSkills(ctx, id, func(rows any) { catalogs <- rows.([]skillInfo) }) }()
	want := func(present bool) {
		t.Helper()
		for {
			select {
			case rows := <-catalogs:
				if slices.ContainsFunc(rows, func(s skillInfo) bool {
					return s.Name == name && !s.ModelInvocable && s.Path == path
				}) == present {
					return
				}
			case err := <-done:
				t.Fatal("catalog stopped", err)
			case <-ctx.Done():
				t.Fatal("no matching catalog", name, present)
			}
		}
	}
	switchTo := func(preset string) {
		t.Helper()
		if _, err := c.Call(ctx, "agentPresets/select", object{"agentId": id, "agentPreset": preset}); err != nil {
			t.Fatal("switch preset")
		}
	}
	want(true)
	// The minimal preset excludes project skills. Its invalidation is
	// forwarded even by older Hosts which do not emit skills/change.
	switchTo("minimal")
	want(false)
	switchTo("standard")
	want(true)
	stop()
	if err := <-done; err != context.Canceled {
		t.Fatal("not detached", err)
	}
}
