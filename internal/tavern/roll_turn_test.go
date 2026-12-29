package tavern

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func rollChat(t *testing.T, cardData string) (*Library, string, string) {
	t.Helper()
	l, card, id := directorLibrary(t, cardData, "")
	if err := l.SetRolls(card, id, true, readRollPanel(t, l, card, id).Revision); err != nil {
		t.Fatal(err)
	}
	return l, card, id
}

func rollReply(calls, text string) string {
	return fmt.Sprintf(`{"choices":[{"index":0,"message":{"role":"assistant","content":%q,"tool_calls":[%s]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"prompt_cache_hit_tokens":1,"completion_tokens":2}}`, text, calls)
}

func TestRollMixedTurn(t *testing.T) {
	l, card, id := rollChat(t, counterCard)
	if err := l.SetRemember(card, id, true, readRememberPanel(t, l, card, id).Revision); err != nil {
		t.Fatal(err)
	}
	const args = `{ "dice": "2d6+3", "target": 4 }`
	const ops = `{"ops":[{"op":"add","path":"/count","value":2,"why":"travel"}]}`
	requests := 0
	var proposal string
	var total int
	rememberExchange(t, func(request string) (string, string) {
		requests++
		var body struct {
			Messages []struct {
				Role, Content string
				ID            string `json:"tool_call_id"`
				Calls         []struct {
					Function struct{ Name, Arguments string }
				} `json:"tool_calls"`
			}
			Tools []struct{ Function struct{ Name string } }
		}
		if err := json.Unmarshal([]byte(request), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Tools) != 3 || body.Tools[1].Function.Name != "roll" || strings.Contains(request, "quiet\"") {
			t.Fatal("wrong capabilities or private state")
		}
		switch requests {
		case 1:
			calls := strings.Join([]string{stateWireCall("counter", ops), rollCall("die", args), memoryCall("note", rememberArgs), rollCall("invalid", `{"dice":"d1"}`)}, ",")
			return rollReply(calls, "before "), "application/json"
		case 2:
			m := body.Messages[len(body.Messages)-5:]
			if m[0].Role != "assistant" || m[0].Content != "before " || len(m[0].Calls) != 4 || m[0].Calls[1].Function.Arguments != args {
				t.Fatal("changed assistant request")
			}
			for i, key := range []string{"counter", "die", "note", "invalid"} {
				v := m[i+1]
				if v.Role != "tool" || v.ID != key {
					t.Fatal("detached receipt")
				}
				var report struct {
					Status    string
					Committed *bool
					Result    struct {
						Total, AcceptedCount int
						ProposalID           string
					}
					Error struct{ Code string }
				}
				if err := json.Unmarshal([]byte(v.Content), &report); err != nil {
					t.Fatal(err)
				}
				switch key {
				case "counter":
					if report.Status != "staged" || report.Committed != nil || report.Result.AcceptedCount != 1 {
						t.Fatal("state receipt")
					}
				case "die":
					total = report.Result.Total
					if report.Committed == nil || !*report.Committed || total < 5 || total > 15 {
						t.Fatal("roll receipt")
					}
				case "note":
					proposal = report.Result.ProposalID
					if proposal == "" || report.Status != "staged" || strings.Contains(v.Content, "quiet lighthouse") {
						t.Fatal("memory receipt")
					}
				case "invalid":
					if report.Status != "rejected" || report.Error.Code != "invalid_argument" {
						t.Fatal("invalid roll")
					}
				}
			}
			if len(readRememberPanel(t, l, card, id).Proposals) != 0 || len(readRollPanel(t, l, card, id).Receipts) != 0 {
				t.Fatal("published uncommitted reply")
			}
			return rollReply(stateWireCall("counter", ops), "after"), "application/json"
		default:
			t.Fatal("unexpected request")
		}
		return "", ""
	})
	chat, err := l.Generate(t.Context(), card, id, "question", Channel{Endpoint: "https://api.deepseek.com", Model: "test"}, Channel{}, func(string) {})
	if err != nil || requests != 2 {
		t.Fatal("generation", err)
	}
	if chat.Messages[len(chat.Messages)-1].Content != "before after" || chat.RememberPending != 1 {
		t.Fatal("incomplete logical reply")
	}
	entries := readRollPanel(t, l, card, id).Receipts
	if len(entries) != 2 || entries[0].Total != total || entries[1].Status != "rejected" {
		t.Fatal("missing bound rolls")
	}
	if p := readRememberPanel(t, l, card, id).Proposals; len(p) != 1 || p[0].ID != proposal || p[0].Source != entries[0].Source {
		t.Fatal("proposal identity changed")
	}
	if !stateEqual(stateRead(t, l, card, id).Values.(storyObject)["count"], 4) {
		t.Fatal("not exactly one application per call")
	}
	if costs, err := l.PathUsage(card, id); err != nil || len(costs) != 1 || costs[0].PromptTokens != 6 || costs[0].CacheHitTokens != 2 || costs[0].CompletionTokens != 4 {
		t.Fatal("wrong usage aggregation", err)
	}
	if exp, err := l.Export(card, id); err != nil || strings.Contains(string(exp), "2d6+3") || strings.Contains(string(exp), "quiet lighthouse") {
		t.Fatal("private tools exported", err)
	}
}

func TestRollCandidateAndContinuation(t *testing.T) {
	for _, stream := range []bool{true, false} {
		t.Run(fmt.Sprint(stream), func(t *testing.T) {
			l, card, id := rollChat(t, rememberCard)
			requests := 0
			rememberExchange(t, func(request string) (string, string) {
				requests++
				if requests == 2 {
					if strings.Contains(request, "discarded") || !strings.Contains(request, "original") {
						t.Fatal("combined candidates")
					}
					return `{"choices":[{"index":1,"message":{"content":"discarded"},"finish_reason":"aborted"},{"index":0,"message":{"role":"assistant","content":""},"finish_reason":"stop"}]}`, "application/json"
				}
				if requests > 2 {
					t.Fatal("extra request")
				}
				die := rollCall("die", `{"dice":"d6"}`)
				if !stream {
					return rollReply(die, "original"), "application/json"
				}
				event := func(content string) string { return "data: " + content + "\n\n" }
				start := `{"choices":[{"index":0,"delta":{"role":"assistant","content":"original","tool_calls":[` + strings.Replace(die, "{", `{"index":7,`, 1) + `]}}]}`
				return event(start) + event(`{"choices":[{"index":1,"delta":{"content":"discarded"},"finish_reason":"aborted"}]}`) + event(`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`) + "data: [DONE]\n\n", "text/event-stream"
			})
			chat, err := l.Generate(t.Context(), card, id, "question", Channel{Endpoint: "https://api.deepseek.com", Model: "test"}, Channel{}, func(string) {})
			if err != nil || requests != 2 || chat.Messages[len(chat.Messages)-1].Content != "original" || len(readRollPanel(t, l, card, id).Receipts) != 1 {
				t.Fatal("lost original completion", err)
			}
		})
	}
}

func TestRollIncompleteTurn(t *testing.T) {
	for _, tc := range []struct {
		name            string
		want            error
		requests, draws int
	}{
		{"limit", errRollBudget, 4, 3}, {"overflow", errRollProtocol, 1, 0}, {"missing-role", errRollProtocol, 1, 0}, {"bad-second", errInvalidReply, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, card, id := rollChat(t, counterCard)
			if err := l.SetRemember(card, id, true, readRememberPanel(t, l, card, id).Revision); err != nil {
				t.Fatal(err)
			}
			requests := 0
			rememberExchange(t, func(request string) (string, string) {
				requests++
				die := rollCall("die", `{"dice":"d6"}`)
				switch tc.name {
				case "overflow":
					return rollReply(strings.Repeat(stateWireCall("c", "{}")+",", 65)+die, "no draw"), "application/json"
				case "missing-role":
					return strings.Replace(rollReply(die, "no draw"), `"role":"assistant",`, "", 1), "application/json"
				case "bad-second":
					if requests == 2 {
						return "{}", "application/json"
					}
				}
				state := stateWireCall("state", `{"ops":[{"op":"add","path":"/count","value":1,"why":"move"}]}`)
				return rollReply(state+","+die+","+memoryCall("note", rememberArgs), "draft"), "application/json"
			})
			_, err := l.Generate(t.Context(), card, id, "question", Channel{Endpoint: "https://api.deepseek.com", Model: "test"}, Channel{}, func(string) {})
			if !errors.Is(err, tc.want) || requests != tc.requests {
				t.Fatal("did not stop", requests, err)
			}
			path, _ := l.path(card, id)
			ledger, err := readRolls(path)
			if err != nil || len(ledger.Records) != tc.draws {
				t.Fatal("wrong number of durable draws", err)
			}
			if len(readRollPanel(t, l, card, id).Receipts) != 0 || len(readRememberPanel(t, l, card, id).Proposals) != 0 || !stateEqual(stateRead(t, l, card, id).Values.(storyObject)["count"], 0) {
				t.Fatal("committed candidate effects")
			}
		})
	}
}

func TestRollNotOffered(t *testing.T) {
	for _, tc := range []struct {
		name, endpoint, card string
		enabled              bool
	}{
		{"default", "https://api.deepseek.com", rememberCard, false},
		{"provider", "https://example.invalid", rememberCard, true},
		{"card", "https://api.deepseek.com", `{"name":"Guide","extensions":{"dshgo":{"tools":{"roll":{"disabled":true}}}}}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, card, id := directorLibrary(t, tc.card, "")
			if tc.enabled {
				if err := l.SetRolls(card, id, true, readRollPanel(t, l, card, id).Revision); err != nil {
					t.Fatal(err)
				}
			}
			requests := 0
			rememberExchange(t, func(request string) (string, string) {
				requests++
				if requests > 1 || strings.Contains(request, `"name":"roll"`) {
					t.Fatal("unapproved follow-up")
				}
				return rollReply(rollCall("die", `{"dice":"d6"}`), "ordinary"), "application/json"
			})
			_, err := l.Generate(t.Context(), card, id, "question", Channel{Endpoint: tc.endpoint, Model: "test"}, Channel{}, func(string) {})
			if err != nil {
				t.Fatal(err)
			}
			path, _ := l.path(card, id)
			if ledger, err := readRolls(path); err != nil || len(ledger.Records) != 0 {
				t.Fatal("persisted unsolicited roll", err)
			}
		})
	}
}
