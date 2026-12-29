package tavern

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

func addScript(t *testing.T, l *Library, card, id, content string) scriptSelection {
	t.Helper()
	row := scriptRow{"type": "script", "id": "test", "content": content, "enabled": true,
		"button": scriptRow{"buttons": []scriptRow{{"name": "Save"}, {"name": "Hidden", "visible": false}}}}
	if _, err := l.ImportGlobalScripts(encoded(row)); err != nil {
		t.Fatal(err)
	}
	items, err := l.ChatScripts(card, id, "")
	if err != nil || len(items.Scripts) != 1 {
		t.Fatal("missing catalog", err)
	}
	return scriptSelection{card: card, chat: id, digest: items.Scripts[0].Digest}
}

func TestScriptSelectedBranch(t *testing.T) {
	const history = `{"chat_metadata":{"variables":{"score":1}}}
{"mes":"hello","name":"Guest","is_user":true}
{"mes":"hidden","is_system":true}
{"name":"Bird","mes":"port","swipes":["port","alternate"],"swipe_id":0}`
	l, card, id := directorLibrary(t, `{"name":"Bird"}`, history)
	key := addScript(t, l, card, id, `
	  $(function () {
	    eventOn(getButtonEvent("Save"), async () => {
	      const visible = getChatMessages("0-{{lastMessageId}}")
	      await triggerSlash("/echo " + visible.map(m => m.message).join(","))
	      await updateVariablesWith(v => {v.score += 2;return v}, {type:"chat"})
	      await triggerSlash("/setinput " + getVariables().score)
	    })
	  })`)
	for _, invalid := range []string{"Hidden", "Unknown"} {
		if _, err := l.RunScript(t.Context(), card, id, key.digest, invalid); !errors.Is(err, errScriptStale) {
			t.Fatal("unexpected button ran", err)
		}
	}
	got, err := l.RunScript(t.Context(), card, id, key.digest, "Save")
	if err != nil || !got.Changed || got.Input == nil || *got.Input != "3" || len(got.Echoes) != 1 || got.Echoes[0] != "hello,port" {
		t.Fatal("button, message projection or result", err)
	}
	if _, err = l.RunScript(t.Context(), card, id, key.digest, "Save"); !errors.Is(err, errScriptStale) {
		t.Fatal("prior snapshot reused", err)
	}
	fresh := &Library{dir: l.dir}
	if raw, err := fresh.Original(card, id); err != nil || string(raw) != history {
		t.Fatal("modified imported history", err)
	}
	for _, choice := range []struct {
		node     int
		expected string
	}{{3, "3"}, {4, ""}, {3, "3"}} {
		if _, err = fresh.Change(card, id, choice.node, "select", ""); err != nil {
			t.Fatal(err)
		}
		if savedLocal(t, fresh, card, id).get("score") != choice.expected {
			t.Fatal("lost swipe isolation")
		}
	}
	chat, err := fresh.SendOnly(card, id, "Score {{getvar::score}}")
	if err != nil || chat.Messages[len(chat.Messages)-1].Content != "Score 3" {
		t.Fatal("next turn could not read saved state", err)
	}
}

func TestScriptEmptyChatAndAbort(t *testing.T) {
	for _, tc := range []struct{ name, source, code string }{
		{"header", `await replaceVariables({flag:true})`, ""},
		{"throw", `await replaceVariables({flag:true}); await triggerSlash("/echo never");throw Error("private")`, "tavern/script-failed"},
		{"global", `await replaceVariables({flag:true},{type:"global"})`, "tavern/script-failed"},
		{"readonly", `await triggerSlash("/setinput")`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, card, id := directorLibrary(t, `{"name":"Bird"}`, "")
			key := addScript(t, l, card, id, tc.source)
			got, err := l.RunScript(t.Context(), card, id, key.digest, "")
			wantWrite := tc.name == "header"
			if (err == nil) != (tc.code == "") || err != nil && err.Error() != tc.code || got.Changed != wantWrite || len(got.Echoes) != 0 {
				t.Fatal("wrong transaction outcome", err)
			}
			if wantWrite {
				if savedLocal(t, l, card, id)["flag"] != true {
					t.Fatal("empty chat lost header variables")
				}
			} else {
				path, _ := l.path(card, id)
				if _, err = os.Stat(path + ".tree"); !os.IsNotExist(err) {
					t.Fatal("unexpected chat write")
				}
			}
			if tc.name == "readonly" && (got.Input == nil || *got.Input != "") {
				t.Fatal("explicit empty input lost")
			}
		})
	}
}

func TestScriptProtectedSources(t *testing.T) {
	for _, tc := range []struct{ card, history string }{
		{`{"name":"Bird","extensions":{"dshgo":{"director":{"secretSlots":[{}]}}}}`, ""},
		{`{"name":"Bird"}`, `{"chat_metadata":{"dshgoSecretRuntime":{}}}`},
		{`{"name":"Bird"}`, "{}\n" + `{"mes":"hidden","is_system":true,"extra":{"dshgo":{"tavernState":{"dshgoDirectorProtected":true}}}}
{"mes":"leaf"}`},
	} {
		l, card, id := directorLibrary(t, tc.card, tc.history)
		key := addScript(t, l, card, id, `throw Error("should not run")`)
		if _, err := l.RunScript(t.Context(), card, id, key.digest, ""); !errors.Is(err, errScriptProtected) {
			t.Fatal("protected snapshot", err)
		}
	}
}

func TestScriptPackProtection(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Guide","first_mes":"Welcome"}`, "")
	room := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	addBound(t, l, room, directorEveryPack(t, l, "ordinary", `{"director":{"secretSlots":null}}`))
	key := addScript(t, l, card, id, `
		await triggerSlash("/echo " + getChatMessages(-1)[0].message)
		eventOnButton("Save", () => triggerSlash("/setinput draft"))
	`)
	in, err := l.scriptInput(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	// Bindings can change without changing either the tree or script digest.
	global := PackTarget{Kind: "global"}
	guard := addBound(t, l, global, directorEveryPack(t, l, "protected", `{"director":{"secretSlots":{}}}`))
	for _, button := range []string{"", "Save"} {
		got, err := l.RunScript(t.Context(), card, id, key.digest, button)
		if !errors.Is(err, errScriptProtected) || got.Input != nil || len(got.Echoes) != 0 {
			t.Errorf("protected pack allowed action %q: %v", button, err)
		}
	}
	draft := "discard"
	out := scriptvm.Result{Variables: map[string]any{"flag": true}, Input: &draft}
	got, err := l.publishScript(t.Context(), key, in.Variables, out)
	if !errors.Is(err, errScriptProtected) || got.Input != nil || got.Changed || savedLocal(t, l, card, id)["flag"] != nil {
		t.Error("published after a protected binding became active", err)
	}
	editBound(t, l, global, PackEdit{Kind: "setEnabled", BindingID: guard, Enabled: new(false)})
	got, err = l.RunScript(t.Context(), card, id, key.digest, "Save")
	if err != nil || got.Input == nil || *got.Input != "draft" || len(got.Echoes) != 1 || got.Echoes[0] != "Welcome" {
		t.Fatal("inactive guard blocked an ordinary binding", err)
	}
}

func TestScriptRecheckBeforePublish(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Guide","first_mes":"first"}`, "")
	key := addScript(t, l, card, id, `await replaceVariables({flag:true})`)
	in, err := l.scriptInput(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	draft := "old branch"
	out := scriptvm.Result{Variables: map[string]any{"flag": true}, Input: &draft}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = l.publishScript(cancelled, key, in.Variables, out); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled publish", err)
	}
	if _, err = l.SendOnly(card, id, "new message"); err != nil {
		t.Fatal(err)
	}
	before, err := l.Export(card, id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := l.publishScript(t.Context(), key, in.Variables, out)
	if !errors.Is(err, errScriptStale) || got.Input != nil || got.Changed {
		t.Fatal("stale result accepted")
	}
	if after, err := l.Export(card, id); err != nil || !bytes.Equal(before, after) {
		t.Fatal("overwrote concurrent turn", err)
	}
}

func TestScriptWithdrawnOrDeleted(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Guide","first_mes":"hello"}`, "")
	key := addScript(t, l, card, id, `await triggerSlash("/echo hello")`)
	in, err := l.scriptInput(t.Context(), key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.SetGlobalScriptEnabled("test", false); err != nil {
		t.Fatal(err)
	}
	if _, err = l.publishScript(t.Context(), key, in.Variables, scriptvm.Result{Echo: []string{"hello"}}); !errors.Is(err, errScriptStale) {
		t.Fatal("disabled script returned stale output", err)
	}
	if _, err = l.SetGlobalScriptEnabled("test", true); err != nil {
		t.Fatal(err)
	}
	if err = l.DeleteChat(card, id); err != nil {
		t.Fatal(err)
	}
	if _, err = l.publishScript(t.Context(), key, in.Variables, scriptvm.Result{Variables: map[string]any{"x": true}}); !errors.Is(err, errScriptStale) {
		t.Fatal("deleted chat accepted stale write", err)
	}
	path, _ := l.path(card, id)
	if _, err = os.Stat(path + ".tree"); !os.IsNotExist(err) {
		t.Fatal("recreated deleted chat")
	}
}
