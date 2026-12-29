package tavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Exercise the provider-specific request path without sending any chat data.
type rememberTransport func(*http.Request) (*http.Response, error)

func (f rememberTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func rememberExchange(t *testing.T, serve func(string) (string, string)) {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = rememberTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		if r.URL.Host != "api.deepseek.com" && r.URL.Host != "example.invalid" {
			return nil, fmt.Errorf("unexpected host")
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		body, typ := serve(string(raw))
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{typ}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
}

const rememberArgs = `{"text":"quiet lighthouse","keywords":["harbor"]}`
const rememberCard = `{"name":"Guide","first_mes":"hello"}`

func memoryCall(id, args string) string {
	return strings.Replace(stateWireCall(id, args), "update_state", "remember", 1)
}

func TestRememberModelRequests(t *testing.T) {
	for _, tc := range []struct {
		name, finish                                                         string
		off, otherHost, blocked, stream, toolOnly, mixed, invalid, collision bool
	}{
		{name: "plain", finish: "tool_calls", toolOnly: true},
		{name: "stream", finish: "stop", stream: true},
		{name: "mixed", finish: "stop", mixed: true},
		{name: "duplicate", finish: "stop", mixed: true, collision: true},
		{name: "truncated", finish: "length"},
		{name: "invalid", finish: "tool_calls", invalid: true},
		{name: "other endpoint", finish: "stop", otherHost: true},
		{name: "disabled", finish: "stop", off: true},
		{name: "veto", finish: "stop", blocked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := rememberCard
			if tc.mixed {
				raw = counterCard
			}
			if tc.blocked {
				raw = `{"name":"Guide","extensions":{"dshgo":{"tools":{"remember":{"disabled":true}}}}}`
			}
			l, card, id := directorLibrary(t, raw, "")
			if !tc.off {
				if err := l.SetRemember(card, id, true, readRememberPanel(t, l, card, id).Revision); err != nil {
					t.Fatal(err)
				}
			}
			offer := !tc.off && !tc.otherHost && !tc.blocked
			requests := 0
			rememberExchange(t, func(request string) (string, string) {
				requests++
				var got struct {
					Tools []struct {
						Function struct {
							Name   string
							Strict *bool
						}
					}
					Thinking struct{ Type string }
				}
				if err := json.Unmarshal([]byte(request), &got); err != nil {
					t.Fatal(err)
				}
				n := 0
				if tc.mixed {
					n++
				}
				if offer {
					n++
				}
				if len(got.Tools) != n {
					t.Fatalf("got %d tools, expected %d", len(got.Tools), n)
				}
				if offer {
					f := got.Tools[n-1].Function
					if f.Name != "remember" || f.Strict == nil || *f.Strict || got.Thinking.Type != "disabled" {
						t.Fatal("wrong memory capability")
					}
				}
				if tc.mixed {
					f := got.Tools[0].Function
					if f.Name != "update_state" || f.Strict == nil || !*f.Strict {
						t.Fatal("lost strict state capability")
					}
				}
				args := rememberArgs
				if tc.invalid {
					args = "{}"
				}
				calls := memoryCall("note", args)
				if tc.mixed {
					key := "increment"
					if tc.collision {
						key = "note"
					}
					calls += "," + stateWireCall(key, `{"ops":[{"op":"add","path":"/count","value":2,"why":"sail"}]}`)
				}
				if tc.stream {
					start := fmt.Sprintf(`{"id":"note","index":0,"type":"function","function":{"name":"remember","arguments":%q}}`, args[:6])
					end := fmt.Sprintf(`{"index":0,"function":{"arguments":%q}}`, args[6:])
					return "data: " + string(stateWireFrame(start, "null")) + "\n\n" + directEvent(end, string(encoded(tc.finish))) + "data: [DONE]\n\n", "text/event-stream"
				}
				text := "answer"
				if tc.toolOnly {
					text = ""
				}
				return fmt.Sprintf(`{"choices":[{"message":{"content":%q,"tool_calls":[%s]},"finish_reason":%q}]}`, text, calls, tc.finish), "application/json"
			})
			ch := Channel{Endpoint: "https://api.deepseek.com", Model: "test"}
			if tc.otherHost {
				ch.Endpoint = "https://example.invalid"
			}
			var out strings.Builder
			chat, err := l.Generate(t.Context(), card, id, "question", ch, Channel{}, func(text string) { out.WriteString(text) })
			if err != nil {
				t.Fatal(err)
			}
			if requests != 1 {
				t.Fatalf("unexpected request count %d", requests)
			}
			p := readRememberPanel(t, l, card, id)
			want := 0
			if offer && !tc.collision && !tc.invalid && tc.finish != "length" {
				want = 1
			}
			if chat.RememberPending != want || len(p.Proposals) != want || len(p.Facts) != 0 {
				t.Fatalf("projection %d panel %d facts %d, expected %d pending", chat.RememberPending, len(p.Proposals), len(p.Facts), want)
			}
			if want > 0 && (p.Proposals[0].Text != "quiet lighthouse" || p.Proposals[0].Keywords[0] != "harbor") {
				t.Fatal("wrong proposal")
			}
			exp, err := l.Export(card, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, data := range [][]byte{[]byte(out.String()), encoded(chat), exp} {
				if bytes.Contains(data, []byte("quiet lighthouse")) {
					t.Fatal("exposed pending proposal")
				}
			}
			if tc.mixed {
				count := 2
				if tc.collision {
					count = 0
				}
				if !stateEqual(stateRead(t, l, card, id).Values.(storyObject)["count"], count) {
					t.Fatal("mixed state update")
				}
			}
		})
	}
}
