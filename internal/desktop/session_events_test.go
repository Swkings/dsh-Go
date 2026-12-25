package desktop

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestSessionListEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	updates := make(chan dsh.Event, 32)
	s := New(func(key string, value any) {
		if key == "tool:list" {
			e, ok := value.(map[string]any)["value"].(dsh.Event)
			if !ok {
				t.Error("session subscription stopped unexpectedly")
			}
			select {
			case updates <- e:
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal("test connection failed")
	}
	other, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	wait := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case e := <-updates:
				if e.Type == kind {
					return e
				}
			case <-ctx.Done():
				t.Fatal("missing session event", kind)
			}
		}
	}
	if err := s.Subscribe("list", "sessions", nil); err != nil {
		t.Fatal(err)
	}
	wait("ready")
	id, err := other.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	wait("sessions")
	rows, err := s.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].SessionID != id {
		t.Fatal("remote creation missing from session/list", err)
	}
	// The isolated engine has no provider credentials, so the turn ends locally.
	if err = other.Prompt(ctx, id, "hello", "1dea8c9d-c739-40c2-a193-dd69ff4c8501"); err != nil {
		t.Fatal(err)
	}
	for _, running := range []bool{true, false} {
		if e := wait("status"); e.SessionID != id || e.Running != running {
			t.Fatal("wrong running status for unopened session")
		}
	}
	s.Unsubscribe("list")
}
