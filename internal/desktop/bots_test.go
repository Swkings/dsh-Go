package desktop

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// These are the same captured responses as the Dart DS Bot compatibility tests.
func TestBotTeam(t *testing.T) {
	raw, err := os.ReadFile("../../packages/dsh_client/test/fixtures/dsbot_v023_mobile.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	var mutations atomic.Int32
	s := authenticatedHost(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/bot" || r.Method != "POST" {
			t.Error("wrong Bot route")
		}
		var call struct {
			Endpoint string
			Payload  map[string]any
		}
		if err := json.NewDecoder(r.Body).Decode(&call); err != nil {
			t.Error(err)
			return
		}
		switch call.Endpoint {
		case "hello", "state":
			w.Write(fixture[call.Endpoint])
		case "send":
			if call.Payload["sessionId"] != "s1" || call.Payload["text"] != "hello" {
				t.Error("send used wrong addressing")
			}
			mutations.Add(1)
			w.Write([]byte(`{"ok":true}`))
		default:
			t.Error("unrequested Bot action")
		}
	})
	team, err := s.Bots(t.Context())
	if err != nil || team.Availability != "ready" || len(team.Bots) != 2 || team.Version != "0.2.3" {
		t.Fatal("team", err)
	}
	data, _ := json.Marshal(team)
	if strings.Contains(string(data), "secrets") || strings.Contains(string(data), "secretRequests") {
		t.Fatal("private Bot state exposed")
	}
	send := BotCommand{Action: "send", ID: "s1", SessionID: "retired", Boot: team.Boot, Text: "hello"}
	if err = s.ChangeBot(t.Context(), send); err == nil {
		t.Fatal("stale conversation accepted")
	}
	send.SessionID = "s1"
	if err = s.ChangeBot(t.Context(), send); err != nil || mutations.Load() != 1 {
		t.Fatal("Bot message not accepted", err)
	}
}

func TestBotAvailability(t *testing.T) {
	for _, row := range []struct {
		code           int
		body, expected string
	}{
		{404, "", "missing"},
		{200, `{"ok":false,"error":{"code":"bot/not-found"}}`, "outdated"},
		{200, `{"ok":true,"value":{"api":null}}`, "outdated"},
		{403, "", ""},
	} {
		s := authenticatedHost(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(row.code); w.Write([]byte(row.body)) })
		team, err := s.Bots(t.Context())
		if team.Availability != row.expected || (err == nil) != (row.expected != "") {
			t.Fatal("unexpected availability", err)
		}
	}
}
