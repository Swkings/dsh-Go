package tavern

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStateModelRequests(t *testing.T) {
	const ops = `{"ops":[{"op":"set","path":"/private","value":"unsafe","why":"no"},{"op":"add","path":"/count","value":4,"why":"sail"}]}`
	for _, tc := range []struct {
		name, finish                        string
		stream, disabled, noText, malformed bool
		count                               int
	}{
		{name: "reply", finish: "stop", count: 4},
		{name: "tool alone", finish: "tool_calls", noText: true, count: 4},
		{name: "split", finish: "tool_calls", stream: true, count: 4},
		{name: "split tool alone", finish: "stop", stream: true, noText: true, count: 4},
		{name: "length", finish: "length", stream: true},
		{name: "disabled", finish: "stop", disabled: true},
		{name: "unparseable", finish: "tool_calls", malformed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, card, id := directorLibrary(t, counterCard, "")
			if tc.disabled {
				if _, err := l.SetStateEnabled(card, id, stateRead(t, l, card, id).Revision, false); err != nil {
					t.Fatal(err)
				}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Messages []Message
					Tools    []storyObject
					Thinking any
				}
				if json.NewDecoder(r.Body).Decode(&request) != nil {
					t.Error("request")
					w.WriteHeader(400)
					return
				}
				raw := string(encoded(request))
				if strings.Contains(raw, "quiet") || strings.Contains(raw, "private") || request.Thinking != nil {
					t.Error("private state or provider flags leaked")
				}
				if tc.disabled {
					if len(request.Tools) != 0 || strings.Contains(raw, "count") {
						t.Error("disabled state offered")
					}
				} else if len(request.Tools) != 1 || !strings.Contains(raw, "update_state") || !strings.Contains(raw, "/count") || strings.Contains(raw, "/twice") || strings.Contains(raw, "strict") {
					t.Error("wrong public capabilities")
				}
				args := ops
				if tc.malformed {
					args = "{"
				}
				content := "reply"
				if tc.noText {
					content = ""
				}
				if tc.stream {
					w.Header().Set("Content-Type", "text/event-stream")
					first := fmt.Sprintf(`{"id":"turn","index":0,"type":"function","function":{"name":"update_state","arguments":%q}}`, args[:13])
					last := fmt.Sprintf(`{"index":0,"function":{"arguments":%q}}`, args[13:])
					fmt.Fprintf(w, "data: "+`{"choices":[{"delta":{"content":%q,"tool_calls":[%s]}}]}`+"\n\n", content, first)
					fmt.Fprint(w, directEvent(last, string(encoded(tc.finish))), "data: [DONE]\n\n")
				} else {
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprintf(w, `{"choices":[{"finish_reason":%q,"message":{"content":%q,"tool_calls":[%s]}}]}`, tc.finish, content, stateWireCall("turn", args))
				}
			}))
			defer srv.Close()
			var text strings.Builder
			if _, err := l.Generate(t.Context(), card, id, "go", Channel{Endpoint: srv.URL, Model: "state"}, Channel{}, func(s string) { text.WriteString(s) }); err != nil {
				t.Fatal(err)
			}
			after := stateRead(t, l, card, id)
			if !stateEqual(after.Values, storyObject{"count": tc.count, "twice": 2 * tc.count, "private": "quiet"}) || strings.Contains(text.String(), "unsafe") {
				t.Fatal(after.Values)
			}
			if tc.count != 0 && (len(after.Changes) != 2 || len(after.Effects) != 2 || len(after.Issues) != 1 || after.Issues[0]["code"] != "hidden") {
				t.Fatal(after.Changes, after.Effects, after.Issues)
			}
			if tc.malformed && (len(after.Issues) != 1 || after.Issues[0]["code"] != "invalid_arguments_json") {
				t.Fatal(after.Issues)
			}
		})
	}
}

func TestStateToolFinalRequest(t *testing.T) {
	l, card, id := directorLibrary(t, counterCard, "")
	run, err := l.beginModelTurn(card, id)
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	p, err := run.prepareState("normal")
	if err != nil || p == nil {
		t.Fatal(err)
	}
	p.offerTool(true)
	request := map[string]any{}
	if p.authorize(request, true, []Message{{"assistant", "prefill"}}) != nil || len(request) != 0 {
		t.Fatal("tool authorized for prefill")
	}
	if p.authorize(request, true, []Message{{"user", "turn"}}) == nil || request["thinking"].(storyObject)["type"] != "disabled" || p.session.plan.tool["function"].(storyObject)["strict"] != true {
		t.Fatal("missing strict tool")
	}
	m := newMacros(macroCard{}, "player")
	m.stateTurn = p
	m.preset = &promptPreset{Context: 30, Slots: []promptSlot{{ID: "chatHistory", Depth: -1}}}
	if _, err := m.assemble(Chat{}, worldInput{}, worldSections{}); err != errPromptBudget {
		t.Fatal("tool not charged to preset", err)
	}
}
