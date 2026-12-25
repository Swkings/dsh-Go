package dsh

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestPetSessionAvailability(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, _ := readCall(t, r)
		searchResult(w, id, object{"items": []object{
			{"sessionId": "legacy"},
			{"sessionId": "cold", "agentAvailable": false},
			{"sessionId": "side", "agentAvailable": true, "origin": "side"},
			{"sessionId": "child", "agentAvailable": true, "origin": "subagent", "parentSessionId": "parent"},
			{"sessionId": "room", "agentAvailable": true, "projections": object{"values": object{"agentPreset": fullCompanionPreset}}},
			{"sessionId": "live", "agentAvailable": true, "running": false},
			{"sessionId": "waiting", "agentAvailable": true, "running": true},
		}})
	})
	rows, err := c.Sessions(t.Context())
	if err != nil || len(rows) != 7 {
		t.Fatal(err, len(rows))
	}
	for _, s := range rows {
		if s.CanPetAsk() != (s.SessionID == "live" || s.SessionID == "waiting") {
			t.Fatal(s.SessionID)
		}
	}
	wire, err := json.Marshal(rows)
	if err != nil || strings.Contains(strings.ToLower(string(wire)), "available") {
		t.Fatal("unexpected change to Wails session data")
	}
}

func TestPetSessionEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx := t.Context()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := c.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].SessionID != id || !rows[0].CanPetAsk() || rows[0].Running {
		t.Fatal("new ordinary session not live", err)
	}
}
