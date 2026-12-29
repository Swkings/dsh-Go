package dsh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestChatUIContent(t *testing.T) {
	deep := func(n int) string {
		return "{\"version\":1,\"other\":" + strings.Repeat("[", n) + strings.Repeat("]", n) + "}"
	}
	for _, tc := range []struct {
		text                  string
		valid, footer, tokens bool
	}{
		{"{\"version\":1}", true, false, false},
		{"\ufeff{\"version\":1,\"hide\":[\"turnFooter\",\"tokenCount\"]} ", true, true, true},
		{"{\"version\":1,\"hide\":[\"tokenCount\",23,null,{},[],\"tokenCount\",\"todoPILL\",\"turnfooter\"]}", true, false, true},
		{"{\"version\":1,\"hide\":false}", true, false, false},
		{"{\"version\":1,\"hide\":[\"turnFooter\"],\"hide\":[\"tokenCount\"]}", true, false, true},
		{"{\"version\":1,\"hide\":[\"turnFooter\"],\"actions\":[\"secret sample\"]}", true, true, false},
		{"{\"Version\":1}", false, false, false},
		{"{\"version\":1.0}", false, false, false},
		{"{\"version\":2}", false, false, false},
		{"{\"version\":1,}", false, false, false},
		{"{\"version\":1}{}", false, false, false},
		{deep(31), true, false, false},
		{deep(32), false, false, false},
		{"{\"version\":1}" + strings.Repeat(" ", chatUIBytes), false, false, false},
	} {
		hidden, valid := parseChatUI(tc.text)
		if valid != tc.valid || hidden != (hiddenChatUI{TurnFooter: tc.footer, TokenCount: tc.tokens}) {
			t.Fatalf("unexpected projection (%d bytes): %#v, valid=%v", len(tc.text), hidden, valid)
		}
		wire, _ := json.Marshal(hidden)
		if strings.Contains(string(wire), "sample") {
			t.Fatal("unrelated host metadata escaped")
		}
	}
}

func TestChatUIHideItems(t *testing.T) {
	for _, key := range []string{"turnFooter", "tokenCount", "reasoningDetails", "activityStrip", "whaleTail", "todoPill", "goalBar", "pluginCapsule"} {
		hidden, valid := parseChatUI(`{"version":1,"hide":["` + key + `","unknown","` + key + `",false,{}],"actions":["host text"]}`)
		wire, _ := json.Marshal(hidden)
		var flags map[string]bool
		if !valid || json.Unmarshal(wire, &flags) != nil || !flags[key] {
			t.Fatalf("missing hide flag %s: %#v", key, hidden)
		}
		for name, value := range flags {
			if name != key && (value || name != "turnFooter" && name != "tokenCount") {
				t.Fatalf("%s leaked a second flag %s", key, name)
			}
		}
	}
}

func TestChatUIPath(t *testing.T) {
	for _, tc := range []struct{ skill, home, want string }{
		{"/srv/custom/skills/dsh-go-ui/SKILL.md", "/home/person", "/srv/custom/dsh-go/ui.json"},
		{"/srv/custom/skills/dsh-go-ui/", "", "/srv/custom/dsh-go/ui.json"},
		{"skills/dsh-go-ui/SKILL.md", "/home/person/", "/home/person/.dsh/dsh-go/ui.json"},
		{"", "C:\\Users\\Example", "C:/Users/Example/.dsh/dsh-go/ui.json"},
		{"/srv/../secret/skills/dsh-go-ui", "", ""},
		{"//server/share/skills/dsh-go-ui/SKILL.md", "", ""},
		{"https://outside/skills/dsh-go-ui/SKILL.md", "", ""},
		{"", "relative", ""},
		{"", "", ""},
	} {
		list := []skillInfo{{Name: "not-ui", Path: "/bad/skills/dsh-go-ui"}, {Name: "dsh-go-ui", Path: tc.skill}}
		if chatUIPath(list, tc.home) != tc.want {
			t.Fatalf("unexpected path for fixture %q", tc.skill)
		}
	}
}

func TestChatUIRead(t *testing.T) {
	const file = "/custom/dsh-go/ui.json"
	for _, version := range []string{"first", "different", ""} {
		calls := 0
		c := profileClient(t, func(method string, args object) object {
			calls++
			if method != "workspaceFiles/read" || args["workspaceFileScopeId"] != "current" || args["path"] != file || len(args) != 3 {
				t.Fatal("misdirected UI read")
			}
			span := obj(args["range"])
			if span["offset"] != float64(calls) || span["limit"] != float64(5000) {
				t.Fatal("incorrect range")
			}
			page := object{"lines": 1, "offset": 1, "text": "{\"version\":1,", "version": "first", "eof": false}
			if calls == 2 {
				page = object{"lines": 1, "offset": 2, "text": "\"hide\":[\"tokenCount\"]}", "version": version, "eof": true}
			}
			return object{"ok": true, "value": page}
		})
		hidden, valid, err := c.readChatUI(t.Context(), "current", file)
		if err != nil || calls != 2 || valid != (version == "first") || hidden.TokenCount != valid {
			t.Fatal("mixed pages or dropped a valid page")
		}
	}
	for _, code := range []string{"workspace-file/not-found", "workspace-file/not-regular-file", "workspace-file/not-text", "workspace-file/too-large", "gateway/forbidden"} {
		c := profileClient(t, func(method string, args object) object {
			return object{"ok": false, "error": object{"code": code, "message": "local details"}}
		})
		hidden, valid, err := c.readChatUI(t.Context(), "current", file)
		absent := code == "workspace-file/not-found" || code == "workspace-file/not-regular-file"
		if valid != absent || hidden != (hiddenChatUI{}) || (err != nil) != (code == "gateway/forbidden") {
			t.Fatal("wrong handling of", code)
		}
	}
}

func TestChatUIEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal("cannot log in to the isolated engine")
	}
	defer c.Close()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	m, err := c.link(ctx)
	if err != nil || m.home == "" || filepath.Dir(root) != filepath.Dir(m.home) {
		t.Fatal("expected an isolated handshake home")
	}
	source := filepath.Join(m.home, ".dsh", "dsh-go", "ui.json")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	id, err := c.CreateWithPreset(ctx, root, "", "standard")
	if err != nil {
		t.Fatal("cannot create isolated conversation")
	}
	next := make(chan hiddenChatUI, 8)
	done := make(chan error, 1)
	go func() { done <- c.WatchChatUI(ctx, id, func(item any) { next <- item.(hiddenChatUI) }) }()
	want := func(expected hiddenChatUI) {
		t.Helper()
		select {
		case value := <-next:
			if value != expected {
				t.Fatalf("unexpected flags: %#v", value)
			}
		case <-done:
			t.Fatal("chat UI watch ended before a change")
		case <-ctx.Done():
			t.Fatal("chat UI watch missed update")
		}
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(source, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	want(hiddenChatUI{})
	write("{\"version\":1,\"hide\":[\"tokenCount\"]}")
	want(hiddenChatUI{TokenCount: true})
	write("{\"version\":")
	select {
	case <-next:
		t.Fatal("malformed edit replaced last valid flags")
	case <-time.After(750 * time.Millisecond):
	}
	write("{\"version\":1,\"hide\":[\"turnFooter\"]}")
	want(hiddenChatUI{TurnFooter: true})
	write(`{"version":1,"hide":["turnFooter","tokenCount","reasoningDetails","activityStrip","whaleTail","todoPill","goalBar","pluginCapsule"]}`)
	want(hiddenChatUI{
		TurnFooter: true, TokenCount: true, ReasoningDetails: true, ActivityStrip: true,
		WhaleTail: true, TodoPill: true, GoalBar: true, PluginCapsule: true,
	})
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	want(hiddenChatUI{})
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watch did not stop")
	}
}
