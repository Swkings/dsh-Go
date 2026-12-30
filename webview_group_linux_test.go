//go:build production && webviewtest

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Swkings/dsh-Go/internal/desktop"
	"github.com/Swkings/dsh-Go/internal/tavern"
)

//go:embed build/desktop/webview_group_test.js
var exerciseWebviewGroup string

// Import through the picker only in this group, leaving earlier preset and script lists unchanged.
func webviewGroupPicker(t *testing.T, pick desktop.TavernPicker) desktop.TavernPicker {
	t.Helper()
	const name = "Watch relay.json"
	path := filepath.Join(t.TempDir(), name)
	source, _ := json.Marshal(`
let n = 0
async function signal(actor) {
  const phase = actor + '-' + ++n
  await insertOrAssignVariables({phase})
  await triggerSlash('/echo ' + phase)
}
eventOn('MESSAGE_SENT', () => signal('cue'))
eventOn('MESSAGE_RECEIVED', () => signal(getChatMessages(-1)[0].name))
`)
	preset := `{"main_prompt":"Phase {{getvar::phase}}","extensions":{"tavern_helper":{"scripts":[
		{"id":"relay","enabled":true,"name":"Watch relay","content":` + string(source) + `}]}}}`
	if err := os.WriteFile(path, []byte(preset), 0600); err != nil {
		t.Fatal(err)
	}
	return func(ctx context.Context, kind string) (string, string, func(), error) {
		if kind == "preset" {
			return path, name, nil, nil
		}
		return pick(ctx, kind)
	}
}

func webviewGroupModel(t *testing.T) http.HandlerFunc {
	var requests atomic.Int32
	t.Cleanup(func() {
		if !t.Failed() && requests.Load() != 2 {
			t.Error("expected one group request per speaker")
		}
	})
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string
			Stream   bool
			Messages []struct{ Role, Content string }
		}
		model, phase, reply := "keeper", "cue-2", "Lamp lit"
		turn := requests.Add(1)
		if turn == 2 {
			model, phase, reply = "guide", "Lighthouse-3", "Dock ready"
		}
		if turn > 2 || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&body) != nil ||
			!body.Stream || body.Model != model {
			t.Error("unexpected group speaker, request or credential")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		found := false
		for _, m := range body.Messages {
			if strings.Contains(m.Content, "insertOrAssignVariables") {
				t.Error("group prompt included the script source")
			}
			if m.Role == "system" && strings.Contains(m.Content, "Phase "+phase) {
				found = true
			}
		}
		if !found {
			t.Errorf("speaker %d did not see the preceding event variable", turn)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\""+reply+"\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}
}

func checkWebviewGroup(t *testing.T, library *tavern.Library, host tavern.Character) {
	t.Helper()
	if len(host.Chats) == 0 || host.Chats[0].GroupTitle != "Signal watch" {
		t.Fatal("missing saved group")
	}
	chat, err := library.Open(host.Card.ID, host.Chats[0].ID)
	if err != nil || len(chat.Messages) < 4 || chat.ScriptSent != "" || chat.ScriptReply != "" ||
		chat.ScriptContinuation != "" || len(chat.ScriptContinuations) != 0 {
		t.Fatal("expected saved group lines without reusable script receipts", err)
	}
	for i, want := range []string{"Check signals", "Stand by", "Lamp lit", "Dock ready"} {
		if chat.Messages[len(chat.Messages)-4+i].Content != want {
			t.Fatalf("unexpected saved group line %d", i)
		}
	}
}
