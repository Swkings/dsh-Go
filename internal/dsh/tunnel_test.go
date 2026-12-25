package dsh

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

type terminalLink struct {
	input  chan any
	frames chan object
	done   chan error
	stop   context.CancelFunc
}

func (p terminalLink) next(t *testing.T, ctx context.Context, kind string) object {
	t.Helper()
	for {
		select {
		case f := <-p.frames:
			if f["type"] == kind {
				return f
			}
		case err := <-p.done:
			if e, ok := errors.AsType[*RemoteError](err); ok {
				t.Fatalf("attachment ended before %s: %s", kind, e.Code)
			}
			t.Fatalf("attachment ended before %s: %v", kind, err)
		case <-ctx.Done():
			t.Fatalf("no %s frame", kind)
		}
	}
}

func TestEngineTunnelTerminal(t *testing.T) {
	base, token := testengine.Start(t)
	s := wiretest.Start(t, base, token, true)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	conn, err := wire.Dial(ctx, s.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	session, err := remote.Open(ctx, s.Config, conn)
	if err != nil {
		t.Fatal(err)
	}
	c, err := WithTunnel(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	target := object{"agentId": id, "id": uuid()}
	_, err = c.Call(ctx, "terminal/create", object{"agentId": id, "request": object{"id": target["id"], "cols": 80, "rows": 24}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Call(ctx, "terminal/close", target)
	attach := func() terminalLink {
		t.Helper()
		watch, stop := context.WithCancel(ctx)
		p := terminalLink{input: make(chan any, 1), frames: make(chan object, 64), done: make(chan error, 1), stop: stop}
		go func() {
			defer stop()
			p.done <- c.Duplex(watch, "terminal/attach", target, p.input, func(v any) {
				select {
				case p.frames <- obj(v):
				case <-watch.Done():
				}
			})
		}()
		if p.next(t, ctx, "snapshot")["writable"] != true {
			t.Fatal("new attachment has no input control")
		}
		return p
	}
	first := attach()
	first.input <- object{"type": "resize", "cols": 90, "rows": 31, "sequence": 1}
	if ack := first.next(t, ctx, "ack"); ack["refusal"] != nil || ack["sequence"] != 1 {
		t.Fatal("resize not acknowledged")
	}
	first.input <- object{"type": "write", "sequence": 2, "data": "printf '%s%s\\n' 'wire-' 'reply'\r"}
	var output strings.Builder
	ack := false
	for !ack || !strings.Contains(output.String(), "wire-reply") {
		select {
		case frame := <-first.frames:
			switch frame["type"] {
			case "output":
				output.WriteString(str(frame["data"]))
			case "ack":
				ack = frame["refusal"] == nil && frame["sequence"] == 2
			}
		case <-first.done:
			t.Fatal("write ended the attachment")
		case <-ctx.Done():
			t.Fatal("missing write ack or terminal output")
		}
	}
	second := attach()
	for first.next(t, ctx, "state")["writable"] != false {
	}
	first.input <- object{"type": "resize", "sequence": 3, "cols": 40, "rows": 12}
	if ack := first.next(t, ctx, "ack"); ack["refusal"] != "read-only" || ack["sequence"] != 3 {
		t.Fatal("former controller not refused")
	}
	first.stop()
	select {
	case err := <-first.done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("observer did not detach")
		}
	case <-ctx.Done():
		t.Fatal("observer still attached")
	}
	// Detaching an observer must leave the PTY and current controller alive.
	second.input <- object{"type": "resize", "cols": 92, "rows": 32, "sequence": 1}
	if ack := second.next(t, ctx, "ack"); ack["refusal"] != nil || ack["sequence"] != 1 {
		t.Fatal("current controller lost control")
	}
	rows, err := c.Call(ctx, "terminal/list", object{"sessionId": id})
	if err != nil || len(list(rows)) != 1 {
		t.Fatal("terminal did not survive observer detach")
	}
	info := obj(list(rows)[0])
	if info["cols"] != float64(92) || info["rows"] != float64(32) {
		t.Fatal("resize acknowledged without changing PTY")
	}
	third := attach()
	if _, err := c.Call(ctx, "terminal/close", target); err != nil {
		t.Fatal(err)
	}
	for _, p := range []terminalLink{second, third} {
		select {
		case err := <-p.done:
			if err != nil {
				t.Fatal("attachment close failed")
			}
		case <-ctx.Done():
			t.Fatal("terminal still attached")
		}
	}
	if rows, err := c.Call(ctx, "terminal/list", object{"sessionId": id}); err != nil || len(list(rows)) != 0 {
		t.Fatal("closed terminal still listed")
	}
}
