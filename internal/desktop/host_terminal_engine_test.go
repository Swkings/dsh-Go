package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// A real PTY in the disposable testengine HOME. No existing session, profile,
// Agent, model or shell history is needed.
func TestHostTerminalEngine(t *testing.T) {
	type object = map[string]any
	bridge, err := filepath.Abs("../../runtime/bridge/dsh-go-bridge/lib/index.js")
	if err != nil {
		t.Fatal(err)
	}
	patch := filepath.Join(t.TempDir(), "terminal.json")
	body, err := json.Marshal([]object{
		{"id": "session-telemetry-otel", "disabled": true},
		{"id": "desktop-product-telemetry", "disabled": true},
		{"insert": []object{{"id": "dsh-go-bridge", "name": bridge}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(patch, body, 0600); err != nil {
		t.Fatal(err)
	}
	base, token := testengine.Start(t, "--patch", patch)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	c, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal("isolated engine login failed")
	}
	frames := make(chan object, 64)
	s := New(func(event string, raw any) {
		if !strings.HasPrefix(event, "tool:") {
			return
		}
		select {
		case frames <- raw.(object):
		case <-ctx.Done():
		}
	})
	s.replace(c, nil, "local")
	defer s.Disconnect()
	conn, _ := s.PromptConnection()
	if caps, err := s.Tool(ctx, "terminal/capabilities", object{"connection": conn}); err != nil || caps.(map[string]bool)["ptyUnsupported"] {
		t.Fatal("optional runtime snapshot blocked a working terminal")
	}
	call := func(op string, args object) any {
		t.Helper()
		if args == nil {
			args = object{}
		}
		args["connection"] = conn
		value, err := s.Tool(ctx, "hostTerminal/"+op, args)
		if err != nil {
			t.Fatalf("host terminal %s failed", op)
		}
		return value
	}
	if !call("capabilities", object{"localOnly": true}).(map[string]bool)["hostTerminal"] {
		t.Fatal("missing Host terminal capability")
	}
	if call("environment", nil).(object)["cwd"] == "" || len(call("list", nil).([]any)) != 0 {
		t.Fatal("unexpected initial host pool")
	}
	cwd := filepath.Join(t.TempDir(), "empty dir")
	if err = os.Mkdir(cwd, 0700); err != nil {
		t.Fatal(err)
	}
	const id = "host-fixture"
	tty := call("create", object{"request": object{"id": id, "cols": 80, "rows": 24, "cwd": cwd}}).(object)
	if tty["id"] != id || tty["cwd"] != cwd {
		t.Fatal("initial directory was not honored")
	}
	call("rename", object{"id": id, "title": "fixture"})
	entries := call("list", nil).([]any)
	if len(entries) != 1 || entries[0].(object)["title"] != "fixture" {
		t.Fatal("rename not visible")
	}
	next := func(kind string) object {
		t.Helper()
		for {
			select {
			case event := <-frames:
				if event["done"] == true {
					t.Fatalf("terminal ended before %s", kind)
				}
				frame := event["value"].(object)
				if frame["type"] == kind {
					return frame
				}
			case <-ctx.Done():
				t.Fatalf("waiting for %s", kind)
			}
		}
	}
	watch := func(op string) {
		t.Helper()
		if err := s.Subscribe(op, "hostTerminal/"+op, object{"connection": conn, "id": id}); err != nil {
			t.Fatal(err)
		}
	}
	watch("retain")
	next("retained")
	watch("follow")
	if next("snapshot")["writable"] != true {
		t.Fatal("no input control")
	}
	if err := s.TerminalInput(ctx, "follow", object{"type": "resize", "sequence": 1, "cols": 90, "rows": 31}); err != nil {
		t.Fatal(err)
	}
	if ack := next("ack"); ack["sequence"] != 1 || ack["refusal"] != nil {
		t.Fatal("resize not accepted")
	}
	if err := s.TerminalInput(ctx, "follow", object{"type": "write", "sequence": 2, "data": "printf '%s%s\\n' 'host-' 'reply'\r"}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	acked := false
	for !acked || !strings.Contains(out.String(), "host-reply") {
		select {
		case event := <-frames:
			if event["done"] == true {
				t.Fatal("early EOF")
			}
			frame := event["value"].(object)
			switch frame["type"] {
			case "ack":
				acked = frame["sequence"] == 2 && frame["refusal"] == nil
			case "output":
				out.WriteString(frame["data"].(string))
			}
		case <-ctx.Done():
			t.Fatal("no ordered input or PTY output")
		}
	}
	// The most recent follow controls input. A displaced viewer must not
	// be able to resize the new owner's terminal.
	if err := s.Subscribe("other", "hostTerminal/follow", object{"connection": conn, "id": id}); err != nil {
		t.Fatal(err)
	}
	for next("state")["writable"] != false {
	}
	if err := s.TerminalInput(ctx, "follow", object{"type": "resize", "sequence": 3, "cols": 80, "rows": 24}); err != nil {
		t.Fatal(err)
	}
	if ack := next("ack"); ack["sequence"] != 3 || ack["refusal"] != "read-only" {
		t.Fatal("displaced viewer retained control")
	}
	s.Unsubscribe("other")
	s.Unsubscribe("follow")
	s.Unsubscribe("retain")
	if err := s.TerminalInput(ctx, "follow", object{"type": "write"}); err == nil {
		t.Fatal("detached stream remained writable")
	}
	if len(call("list", nil).([]any)) != 1 {
		t.Fatal("detach terminated the host terminal")
	}
	call("close", object{"id": id})
	if len(call("list", nil).([]any)) != 0 {
		t.Fatal("terminal remained after close")
	}
	if sessions, err := s.Sessions(ctx); err != nil || len(sessions) != 0 {
		t.Fatal("host terminal created a conversation")
	}
}
