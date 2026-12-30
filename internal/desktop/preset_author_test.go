package desktop

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestPresetAuthorConnection(t *testing.T) {
	s, _ := commandHost(t, func(context.Context, string, commandObject) commandObject {
		t.Fatal("reached replacement Host")
		return nil
	})
	if _, err := s.ReadPresetTemplate(t.Context(), "retired", "standard", false); err != errDisconnected {
		t.Fatal(err)
	}
	if _, err := s.BuildPresetFiles(t.Context(), "retired", dsh.PresetDraft{}, ""); err != errDisconnected {
		t.Fatal(err)
	}
}

// The isolated Host has no model credential. Verify the actual creator
// workspace, registry and durable user turn, without installing a bundle.
func TestPresetAuthorEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	events := make(chan dsh.Event, 32)
	s := New(func(name string, value any) {
		if name == "chat" {
			select {
			case events <- value.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("isolated connection failed")
	}
	c, conn, err := s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := s.ReadPresetTemplate(ctx, conn, "standard", false)
	if err != nil || len(tpl.Rows) == 0 || !tpl.HasPersona {
		t.Fatal("missing standard preset", err)
	}
	draft := dsh.PresetDraft{ID: "test-review", Name: "Test review", Prompt: "Review changes.", Source: tpl.Source, BaseID: "standard"}
	for _, row := range tpl.Rows {
		draft.Enabled = append(draft.Enabled, row.Enabled)
	}
	preview, err := s.BuildPresetFiles(ctx, conn, draft, "")
	if err != nil || !strings.Contains(preview.Patch, draft.Prompt) {
		t.Fatal("no preview", err)
	}
	type row = map[string]any
	dir := t.TempDir()
	result, err := c.Call(ctx, "workspace/create", row{"request": row{"path": dir}})
	if err != nil {
		t.Fatal("workspace creation failed")
	}
	workspace := result.(row)["workspace"].(row)["workspaceId"].(string)
	id, err := s.CreateWithPreset(ctx, conn, "", workspace, "cordis")
	if err != nil || id == "" {
		t.Fatal("creator not confirmed", err)
	}
	files, err := s.BuildPresetFiles(ctx, conn, draft, id)
	if err != nil || files != preview {
		t.Fatal("creator projection or files changed", err)
	}
	sessions, err := s.Sessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].SessionID != id || sessions[0].Cwd != dir {
		t.Fatal("lost creator workspace", err)
	}
	if err := s.Watch(id, 0, watchConnection(t, s)); err != nil {
		t.Fatal(err)
	}
	defer s.Unwatch(watchConnection(t, s))
	wait := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == kind && e.SessionID == id {
					return e
				}
			case <-ctx.Done():
				t.Fatal("missing event", kind)
			}
		}
	}
	wait("snapshot")
	text := "Inspect this test bundle only.\n" + files.PackageJSON + "\n" + files.Patch
	const requestID = "4e0640d5-ae37-4170-b243-676f211b3246"
	if err := s.SendWithFiles(ctx, conn, id, text, requestID, nil, nil); err != nil {
		t.Fatal("creator prompt not received")
	}
	user := wait("append").Message
	if user == nil || user.Role != "user" || user.Text != text || user.RequestID != requestID {
		t.Fatal("missing confirmed prompt")
	}
}
