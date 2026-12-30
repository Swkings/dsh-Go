//go:build server && ohos

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTavernGroupSendWithListener(t *testing.T) {
	type obj = map[string]any
	v := openTavern(t)
	card := func(name string) string {
		v.start("TavernCreateCard", name, "Step {{getvar::step}}", "")
		return v.result("").(obj)["id"].(string)
	}
	a, b := card("Alpha"), card("Beta")
	v.start("TavernNewGroup", a, "Guest", obj{
		"title": "Crew", "activation": "listOrder", "maxSpeakersPerTurn": 2,
		"members": []obj{{"characterId": a, "modelRole": "main"}, {"characterId": b, "modelRole": "helper"}},
	}, false)
	id := v.result("").(obj)["id"]
	script, err := json.Marshal(obj{"type": "script", "enabled": true, "content": `
		const seen = []
		async function mark(kind) {
			seen.push(kind + getChatMessages(-1)[0].message)
			await insertOrAssignVariables({step: seen.length})
			await triggerSlash('/echo ' + seen.join(','))
		}
		eventOn('MESSAGE_SENT', () => mark('S:'))
		eventOn('MESSAGE_RECEIVED', () => mark('R:'))
	`})
	if err != nil {
		t.Fatal(err)
	}
	v.start("TavernImportGlobalScripts")
	v.stage("script", "group.json", script)
	v.result("")
	v.start("TavernSendOnly", a, id, "start")
	sent := v.result("").(obj)["scriptSent"].(string)
	v.start("TavernChatScripts", a, id)
	digest := v.result("").(obj)["scripts"].([]any)[0].(obj)["digest"].(string)
	v.start("TavernListenScript", a, id, digest, "view", "", sent, false)
	checkListener := func(item obj, want string) {
		t.Helper()
		output := item["result"].(obj)
		echoes := output["echoes"].([]any)
		if item["retained"] != true || output["changed"] != true || len(echoes) != 1 || echoes[0] != want {
			t.Fatalf("expected one listener preview for %q, got %v", want, echoes)
		}
	}
	checkListener(v.result("").(obj), "S:start")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages json.RawMessage
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || r.URL.Path != "/chat/completions" {
			t.Error("invalid group model request")
			return
		}
		step := map[string]string{"main": "2", "helper": "3"}[req.Model]
		if step == "" || !strings.Contains(string(req.Messages), "Step "+step) {
			t.Error("speaker did not see the last listener update")
		}
		// Chunk boundaries must not become separate MESSAGE_RECEIVED events.
		w.Header().Set("Content-Type", "text/event-stream")
		for _, text := range []string{req.Model, "!"} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", text)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	channel := func(model string) obj { return obj{"endpoint": server.URL, "model": model} }
	v.start("TavernGroupSendWithListener", a, id, "go", "", "turn", "view", channel("main"), channel("helper"))
	for i, speaker := range []struct{ id, model string }{{a, "main"}, {b, "helper"}} {
		for j, delta := range []string{"", speaker.model, "!", ""} {
			frame := companionFrame[event](t, v.replies)
			data, _ := frame.Data.(obj)
			if frame.Name != "tavern:turn" || data["characterId"] != speaker.id || data["delta"] != delta ||
				data["userSaved"] != true || data["total"] != float64(2) {
				t.Fatal("unexpected group progress", i, j)
			}
		}
	}
	result := v.result("").(obj)
	chat, items := result["chat"].(obj), result["results"].([]any)
	if chat["id"] != id || len(chat["messages"].([]any)) != 4 || chat["scriptSent"] != nil || chat["scriptReply"] != nil {
		t.Fatal("completed group turn lost messages or issued a second receipt")
	}
	if len(items) != 1 {
		t.Fatal("expected one preview for the reviewed listener")
	}
	item := items[0].(obj)
	if next := item["digest"].(string); next == "" || next == digest {
		t.Fatal("listener did not advance to the new branch")
	}
	checkListener(item, "S:start,S:go,R:main!,R:helper!")
	v.start("TavernCloseScriptListener", "view")
	v.result("")
}
