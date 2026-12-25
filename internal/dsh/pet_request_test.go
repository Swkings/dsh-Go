package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func petQuestion() object {
	return object{"id": "question-1", "question": "去哪里？", "multiSelect": false, "options": []any{object{"label": "西湖"}, object{"label": "千岛湖"}}}
}

func petPrompt(kind string, request object) object {
	return object{"type": "waterfall", "agentId": "s", "eventId": "wire", "event": kind + "/request", "request": request}
}

func TestPetQuestionProjection(t *testing.T) {
	question := petQuestion()
	p := pendingRequest{Event: Event{EventID: "opaque", Type: "question", Questions: []any{question}}}
	view, id := p.petRequest()
	if view.Kind != "question" || view.EventID != "opaque" || view.Text != "去哪里？" || !reflect.DeepEqual(view.Choices, []string{"西湖", "千岛湖"}) || id != "question-1" {
		t.Fatal("bad single choice")
	}
	view.Choices[1] = "changed"
	answers, err := p.petAnswers("answer", 1)
	if err != nil || !reflect.DeepEqual(answers, []Answer{{ID: id, Selected: []string{"千岛湖"}}}) {
		t.Fatal("did not use the original label")
	}
	question["question"] = strings.Repeat("问", 120)
	question["options"] = []any{object{"label": strings.Repeat("😀", 24)}}
	if got, _ := p.petRequest(); got.Kind != "question" {
		t.Fatal("counted bytes instead of code points")
	}
	for _, test := range []struct {
		key string
		val any
	}{
		{"question", " "}, {"question", strings.Repeat("问", 121)}, {"question", "选\u202E项"},
		{"question", "https://alice:password@example.org"}, {"question", "sk-" + strings.Repeat("ab12", 7)},
		{"question", "••••••"}, {"question", "auth token=abc"}, {"id", ""}, {"detail", "read me"},
		{"question", "dshgo://pair?private"}, {"question", "https://go.chimneys.ai/f#v1.private"},
		{"question", "https://go.dshtui.com/c/abcdefghij/#k=private"},
		{"multiSelect", true}, {"multiSelect", "true"}, {"intent", object{"kind": "plan-review"}}, {"intent", object{}},
		{"options", []any{}}, {"options", []any{object{"label": "A"}, object{"label": "B"}, object{"label": "C"}, object{"label": "D"}}},
		{"options", []any{object{"label": "A"}, object{"label": "A"}}}, {"options", []any{object{"label": "ok", "description": "more"}}},
		{"options", []any{object{"label": " leading"}}}, {"options", []any{object{"label": "a\nb"}}}, {"options", []any{object{"label": "a\u2066"}}},
		{"options", []any{object{"label": "cookie=secret"}}}, {"options", []any{object{"label": strings.Repeat("字", 25)}}},
	} {
		q := petQuestion()
		q[test.key] = test.val
		p.Questions = []any{q}
		got, _ := p.petRequest()
		if got.Kind != "open" || got.Text != "" || len(got.Choices) != 0 {
			t.Fatalf("exposed restricted %s", test.key)
		}
		if _, err := p.petAnswers("answer", 0); err == nil {
			t.Fatalf("answered restricted %s", test.key)
		}
	}
	p.Questions = []any{petQuestion(), petQuestion()}
	if got, _ := p.petRequest(); got.Kind != "open" {
		t.Fatal("accepted questionnaire")
	}
}

func TestPetApprovalArguments(t *testing.T) {
	raw := `{ "command":"echo hi", "cwd":"/work", "args":[true,9007199254740993] }`
	if got := petApprovalText("bash", raw); got != "bash "+raw {
		t.Fatal("did not preserve exact raw JSON")
	}
	for _, test := range []struct {
		name string
		args object
		want string
	}{
		{"pwsh", object{"command": "Get-Item", "cwd": "here"}, `pwsh {"command":"Get-Item","cwd":"here"}`},
		{"write", object{"file_path": "a", "content": "<b>"}, `write {"content":"<b>","file_path":"a"}`},
		{"edit", object{"path": "a", "old_string": "old", "new_string": "new"}, `edit {"new_string":"new","old_string":"old","path":"a"}`},
		{"str_replace_editor", object{"path": "a"}, `str_replace_editor {"path":"a"}`},
		{"web_fetch", object{"url": "https://example.org"}, `web_fetch {"url":"https://example.org"}`},
	} {
		if got := petApprovalText(test.name, test.args); got != test.want {
			t.Errorf("bad complete %s call", test.name)
		}
	}
	for _, bad := range []any{
		nil, `{}`, `{`, `null`, `[]`, `{"command":"a"} {}`, `{"command":"a","command":"b"}`,
		`{"command":"ok","more":[{"a":"first","\u0061":"last"}]}`,
		`{"command":"ok","other":{"\u202e":"value"}}`, `{"command":"echo \u061c"}`,
		`{"command":"ok","nested":["x\u000by"]}`, `{"command":"echo \u0074oken=private"}`,
		`{"command":"ok","\u0074oken":"private"}`, `{"command":"ok","secret":"private"}`,
		object{"command": "echo", "number": float64(9007199254740992)}, object{"command": "echo", "nested": []any{float64(1.2)}},
		object{"command": "hello\u2069"}, object{"command": "ok", "nested": object{"key": "\u2028"}},
		object{"command": "ok", "cwd": strings.Repeat("长", 120)}, object{"command": "ok", "api_key": "not-for-overlay"},
	} {
		if petApprovalText("bash", bad) != "" {
			t.Fatal("unsafe call shown in overlay")
		}
	}
	if petApprovalText("phone", raw) != "" || petApprovalText("mcp__phone__tap", raw) != "" || petApprovalText("other", raw) != "" {
		t.Fatal("phone or unknown call admitted")
	}
}

func TestPetApprovalLifetime(t *testing.T) {
	for _, action := range []string{"duplicate", "finished", "turn", "watch", "rebind", "replay", "wrong-name", "reused-id"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m := &mux{pending: map[string]pendingRequest{}}
			c := &Client{life: t.Context(), mux: m}
			trace := approvalTrace{pet: &petApprovalTrace{client: c, ctx: ctx, seen: map[string]bool{}}}
			emit := func(e Event) {
				raw, _ := json.Marshal(e)
				if strings.Contains(string(raw), "file-body") {
					t.Error("pet-only input reached web view")
				}
			}
			call := object{"type": "tool/call", "data": object{"callId": "call", "name": "write", "arguments": object{"file_path": "a", "content": "file-body"}}}
			result := object{"type": "tool/result", "data": object{"message": object{"toolCallId": "call"}}}
			trace.observe(call, 1)
			if action == "reused-id" {
				trace.observe(result, 2)
				trace.observe(call, 3)
			}
			tool := "write"
			if action == "wrong-name" {
				tool = "edit"
			}
			request := petPrompt("approval", object{"callId": "call", "toolName": tool})
			m.hostEvent(ctx, request)
			e := m.pending["wire"].Event
			trace.host(e, emit)
			if action != "wrong-name" && action != "reused-id" {
				if got := c.PetPending("s"); got == nil || got.Kind != "approval" || !strings.Contains(got.Text, "file-body") {
					t.Fatal("complete current approval not available")
				}
			}
			switch action {
			case "duplicate":
				trace.observe(call, 2)
			case "finished":
				trace.observe(result, 2)
			case "turn":
				trace.observe(object{"type": "turn/end"}, 2)
			case "watch":
				cancel()
			case "rebind":
				replay := approvalTrace{pet: &petApprovalTrace{client: c, ctx: ctx, seen: map[string]bool{}}}
				replay.observe(call, 1)
				replay.host(e, emit)
			case "replay":
				m.hostEvent(ctx, object{"type": "cancel", "eventId": "wire"})
				m.hostEvent(ctx, request)
				next := m.pending["wire"].Event
				if next.EventID == e.EventID {
					t.Fatal("old handle reused")
				}
				trace.host(next, emit)
			}
			if got := c.PetPending("s"); got == nil || got.Kind != "open" || got.Text != "" || len(got.Choices) != 0 {
				t.Fatal("unsafe or expired approval remained actionable")
			}
			if err := c.PetRespond(t.Context(), "s", e.EventID, "allowed-once", 0); err == nil {
				t.Fatal("answered expired prompt")
			}
		})
	}
}

func TestPetGenerationAndScope(t *testing.T) {
	m := &mux{pending: map[string]pendingRequest{}}
	c := &Client{life: t.Context(), mux: m}
	request := petPrompt("user-questions", object{"questions": []any{petQuestion()}})
	m.hostEvent(t.Context(), request)
	first := c.PetPending("s")
	if first == nil || first.EventID == "wire" || first.EventID == "" || c.PetPending("other") != nil || c.PetPending("") != nil {
		t.Fatal("wrong handle or scope")
	}
	for _, test := range []struct {
		session, id, decision string
		index                 int
	}{
		{"s", "wire", "answer", 0}, {"s", "", "answer", 0}, {"", first.EventID, "answer", 0}, {"other", first.EventID, "answer", 0},
		{"s", first.EventID, "allowed-once", 0}, {"s", first.EventID, "decline", 0}, {"s", first.EventID, "answer", -1}, {"s", first.EventID, "answer", 2},
	} {
		if err := c.PetRespond(t.Context(), test.session, test.id, test.decision, test.index); err == nil {
			t.Fatal("invalid answer accepted")
		}
	}
	m.hostEvent(t.Context(), request)
	if c.PetPending("s").EventID != first.EventID {
		t.Fatal("duplicate waterfall replaced live prompt")
	}
	m.retireRequests()
	c.mux = &mux{pending: map[string]pendingRequest{}}
	c.mux.hostEvent(t.Context(), request)
	if c.PetPending("s").EventID == first.EventID || !errors.Is(c.PetRespond(t.Context(), "s", first.EventID, "answer", 1), errNotPending) {
		t.Fatal("old handle crossed reconnect")
	}
}
