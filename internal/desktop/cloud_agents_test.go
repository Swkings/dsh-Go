package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
)

func TestCloudAgentsWithoutDSH(t *testing.T) {
	type object = map[string]any
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	events := make(chan object, 16)
	s := New(func(name string, v any) {
		if name == "agent" {
			select {
			case events <- v.(object):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	start := func() {
		server := wiretest.Start(t, "", "", false)
		conn, err := wire.Dial(ctx, server.Config)
		if err != nil {
			t.Fatal(err)
		}
		session, err := remote.Open(ctx, server.Config, conn)
		if err != nil || session.HasDSH {
			t.Fatal("expected Agent-only tunnel", err)
		}
		c, err := dsh.WithTunnel(ctx, session)
		if err != nil {
			session.Close()
			t.Fatal(err)
		}
		s.replace(c, session, "")
	}
	start()
	if _, err := s.Sessions(ctx); !errors.Is(err, errDisconnected) {
		t.Fatal("chat available without engine", err)
	}
	if err := s.Watch("any", -1, ""); !errors.Is(err, errDisconnected) {
		t.Fatal("chat watch available without engine", err)
	}
	p, err := s.Agent(ctx, "paired-info", nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(op string, args object) (object, error) {
		return s.Agent(ctx, "paired", object{"id": p["id"], "op": op, "args": args})
	}
	if _, err := call("api-keys", nil); err == nil || err.Error() != "gateway/unsupported-operation" {
		t.Fatal("remote settings bypass")
	}
	reply, err := call("list", object{"mode": "fast"})
	if err != nil || reply["backends"] == nil || reply["live"] == nil {
		t.Fatal("list", err)
	}
	checkAgentContextRoutes(t, call)
	if _, err := call("attach", object{"key": "no-such-agent"}); err == nil {
		t.Fatal("attached to missing agent")
	}
	if _, err := call("hive-watch", object{"watch": "test"}); err != nil {
		t.Fatal("hive", err)
	}
	seen := map[any]bool{}
	for !seen["hive"] || !seen["talk"] {
		select {
		case frame := <-events:
			d := frame["data"].(object)
			if frame["paired"] != p["id"] || d["op"] != "hive" || d["watch"] != "test" || d["gone"] == true {
				t.Fatalf("unexpected feed %v, %v", d["op"], d["name"])
			}
			seen[d["name"]] = true
		case <-ctx.Done():
			t.Fatal("missing public hive or talk feed")
		}
	}
	if _, err := call("hive-stop", object{"watch": "test"}); err != nil {
		t.Fatal("stop", err)
	}
	start()
	if _, err := call("list", nil); !errors.Is(err, errPairChanged) {
		t.Fatal("stale route reached a new host", err)
	}
}
