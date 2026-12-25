package dsh

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCommandProtocol(t *testing.T) {
	var writes atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		rpc, args := readCall(t, r)
		reply := object{"ok": true}
		if args["agentId"] != "s" {
			t.Error("unexpected target")
		}
		switch r.URL.Path {
		case "/api/commands/list":
			reply["value"] = []any{
				object{"name": "export", "definitionId": "export-id", "description": "Export"},
				object{"name": "bad name"}, nil,
				object{"name": "plan", "input": object{"hint": "[off|message]", "attachments": true}},
				object{"name": "plugin-2", "input": object{}},
			}
		case "/api/commands/execute":
			writes.Add(1)
			if !reflect.DeepEqual(args["submittedAttachments"], []any{}) {
				t.Error("command missing empty attachment list")
			}
			switch args["line"] {
			case "/inline  result":
				reply["value"] = object{"result": object{"kind": "success", "text": "local"}}
			case "/failed":
				reply["value"] = object{"commandId": "id", "result": object{"kind": "error", "text": "usage"}}
			case "/syntax":
				reply["value"] = object{"result": object{"kind": "error", "text": "invalid"}}
			case "/unknown":
				// An unknown command omits value entirely.
			case "/old":
				w.WriteHeader(404)
				return
			case "/blocked":
				reply = object{"ok": false, "error": object{"code": "permission/denied"}}
			case "/malformed":
				reply["value"] = object{"result": object{"kind": "invalid"}}
			case "/lost":
				panic(http.ErrAbortHandler)
			default:
				t.Error("unexpected command")
			}
		default:
			t.Error("command routed to another operation")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": rpc, "result": reply})
	})
	ctx := t.Context()
	list, err := c.Commands(ctx, "s")
	want := []CommandInfo{{Name: "export", DefinitionID: "export-id", Description: "Export"},
		{Name: "plan", Hint: "[off|message]", TakesInput: true}, {Name: "plugin-2", TakesInput: true}}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Fatal("Host descriptors not preserved")
	}
	for _, test := range []struct {
		line string
		want CommandResult
		err  error
	}{
		{" /inline  result\n", CommandResult{Kind: "success", Text: "local"}, nil},
		{"/failed", CommandResult{CommandID: "id", Kind: "error", Text: "usage"}, nil},
		{"/syntax", CommandResult{Kind: "error", Text: "invalid"}, nil},
		{"/unknown", CommandResult{}, errCommandMissing},
		{"/old", CommandResult{}, errCommandUnavailable},
		{"/malformed", CommandResult{}, errProtocol},
	} {
		got, err := c.ExecuteCommand(ctx, "s", test.line)
		if err != test.err || got != test.want {
			t.Fatal("wrong command result", test.line)
		}
	}
	_, err = c.ExecuteCommand(ctx, "s", "/blocked")
	if rejection, ok := errors.AsType[*RemoteError](err); !ok || rejection.Code != "permission/denied" {
		t.Fatal("lost Host rejection")
	}
	if _, err := c.ExecuteCommand(ctx, "s", "/lost"); err == nil || writes.Load() != 8 {
		t.Fatal("command retried after uncertain outcome")
	}
}

type deadlineProbe struct{ timeout time.Duration }

func (p *deadlineProbe) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	deadline, _ := r.Context().Deadline()
	p.timeout = time.Until(deadline)
	return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
}

func TestCommandDispatch(t *testing.T) {
	probe := new(deadlineProbe)
	ctx := t.Context()
	c := &Client{base: "http://example.invalid", cookie: &http.Cookie{Name: "test"}, life: ctx,
		http: &http.Client{Timeout: 30 * time.Second, Transport: probe}, routes: map[string]subagent{"child": {parent: "s"}}}
	for _, line := range []string{"/", " / ", "plain", " / missing", "/Bad", "/invalid/path", "/has.dot"} {
		if _, err := c.ExecuteCommand(ctx, "s", line); err != errCommandMissing {
			t.Fatal("non-command dispatched", line)
		}
	}
	if _, err := c.Commands(ctx, "child"); err != errCommandUnavailable {
		t.Fatal("listed commands for a child")
	}
	if _, err := c.ExecuteCommand(ctx, "child", "/plan"); err != errCommandUnavailable {
		t.Fatal("dispatched command to a child")
	}
	if probe.timeout != 0 {
		t.Fatal("invalid command reached transport")
	}
	for line, want := range map[string]time.Duration{
		"  /compact\n": 30 * time.Minute, "/compact\targument": 30 * time.Minute,
		"/compact-other": 30 * time.Second, "/permission read-only": 30 * time.Second,
	} {
		_, err := c.ExecuteCommand(ctx, "s", line)
		if err != errCommandUnavailable || probe.timeout > want || probe.timeout < want-time.Second || c.http.Timeout != 30*time.Second {
			t.Fatal("wrong request deadline", line)
		}
	}
}

func TestCommandHistory(t *testing.T) {
	record := func(kind string, id, name, args, result string) object {
		return object{"type": kind, "data": object{"commandId": id, "name": name, "args": args, "kind": result}}
	}
	events := []object{
		record("command/run", "a", "feedback", " private", ""),
		record("command/run", "b", "feedback", " other", ""),
		record("command/done", "b", "", "", "success"),
		record("command/done", "a", "", "", "error"),
	}
	want := []Message{
		{Role: "command", CommandID: "a", Seq: 1, Text: "/feedback"},
		{Role: "command", CommandID: "b", Seq: 2, Text: "/feedback"},
		{Role: "command", CommandID: "b", Seq: 3, CommandKind: "success"},
		{Role: "command", CommandID: "a", Seq: 4, CommandKind: "error"},
	}
	for i, raw := range events {
		m := durableMessage(raw, int64(i+1))
		if m == nil || !reflect.DeepEqual(*m, want[i]) {
			t.Fatal("command identity, completion or privacy lost", i)
		}
	}
}

func TestCommandCatalogChanges(t *testing.T) {
	ctx := t.Context()
	m := &mux{streams: map[string]*subscription{}}
	for _, id := range []string{"s", "other", ""} {
		m.streams[id] = &subscription{session: id, ctx: ctx, queue: make(chan delivery, 4)}
	}
	for _, event := range []string{"commands/change", "skills/change"} {
		m.hostEvent(ctx, object{"type": "emit", "event": event, "args": []any{}})
	}
	m.hostEvent(ctx, object{"type": "emit", "event": "agent-preset/selected", "args": []any{"s", "preset"}})
	for id, want := range map[string]int{"s": 3, "other": 2, "": 0} {
		queue := m.streams[id].queue
		if len(queue) != want {
			t.Fatal("catalog change reached wrong subscriptions")
		}
		for range want {
			if host := (<-queue).host; host == nil || host.Type != "commands" || host.Text != "" {
				t.Fatal("invalid catalog change")
			}
		}
	}
}
