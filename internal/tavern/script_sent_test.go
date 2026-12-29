package tavern

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

const sentHandler = `eventOn(tavern_events.MESSAGE_SENT, async function(){
 if (arguments.length !== 0) throw Error()
 const row = getChatMessages(-1)[0]
 if (getContext().chat.some(x => x.mes === "hidden")) throw Error()
 await triggerSlash("/echo " + row.role + " " + row.name + " " + row.message)
 await insertOrAssignVariables({sent:row.message})
})`

func sentSelection(t *testing.T, l *Library, card string, chat Chat) scriptSelection {
	t.Helper()
	list, err := l.ChatScripts(card, chat.ID, "")
	if err != nil || chat.ScriptSent == "" || chat.ScriptReply != "" || len(list.Scripts) != 1 ||
		!list.Scripts[0].SentAvailable || list.Scripts[0].ReplyAvailable {
		t.Fatal("missing or ambiguous sent review", err)
	}
	return scriptSelection{card: card, chat: chat.ID, digest: list.Scripts[0].Digest, sent: chat.ScriptSent}
}

func TestSentScriptManualScopes(t *testing.T) {
	for _, scope := range []string{"character", "preset"} {
		t.Run(scope, func(t *testing.T) {
			ext := scriptRow{"TavernHelper_scripts": []any{scriptRow{"id": "local", "enabled": true, "content": sentHandler}}}
			data := scriptRow{"name": "Bird"}
			if scope == "character" {
				data["extensions"] = ext
			}
			raw := encoded(scriptRow{"spec": "chara_card_v3", "data": data})
			l, card, id := directorLibrary(t, string(raw), `{"user_name":"Guest","chat_metadata":{}}
{"name":"Bird","mes":"hidden","is_system":true}`)
			if scope == "preset" {
				p, err := l.ImportPreset("Demo", encoded(scriptRow{"main_prompt": "base", "extensions": ext}))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := l.SetPrompts(card, id, PromptChoice{PresetID: p.ID}); err != nil {
					t.Fatal(err)
				}
			}
			var chat Chat
			var err error
			want := "user Guest hello Bird"
			if scope == "character" {
				chat, err = l.SendOnly(card, id, "hello {{char}}")
			} else {
				speaker := "Guide"
				chat, err = l.Narrate(card, id, "  hello {{char}}  ", &speaker)
				want = "system Guide hello Bird"
			}
			if err != nil || savedLocal(t, l, card, id).get("sent") != "" {
				t.Fatal("manual write failed or ran an imported script", err)
			}
			k := sentSelection(t, l, card, chat)
			ctx := t.Context()
			if _, err := l.RunReplyScript(ctx, card, id, k.digest, k.sent); !errors.Is(err, errScriptStale) {
				t.Fatal("reply endpoint consumed a sent offer", err)
			}
			for _, invalid := range []string{"", "1"} {
				if _, err := l.RunSentScript(ctx, card, id, k.digest, invalid); !errors.Is(err, errScriptStale) {
					t.Fatal("missing receipt or message index authorized an event", err)
				}
			}
			out, err := l.RunSentScript(ctx, card, id, k.digest, k.sent)
			if err != nil || !out.Changed || len(out.Echoes) != 1 || out.Echoes[0] != want || savedLocal(t, l, card, id).get("sent") != "hello Bird" {
				t.Fatal("wrong role, saved text or scope", err)
			}
			if _, err := l.RunSentScript(ctx, card, id, k.digest, k.sent); !errors.Is(err, errScriptStale) {
				t.Fatal("reused sent review", err)
			}
			path, err := l.path(card, id)
			if err != nil {
				t.Fatal(err)
			}
			branch, err := os.ReadFile(path + ".tree")
			if err != nil {
				t.Fatal(err)
			}
			exported, err := l.Export(card, id)
			if err != nil || bytes.Contains(branch, []byte(k.sent)) || bytes.Contains(exported, []byte(k.sent)) {
				t.Fatal("sent receipt persisted", err)
			}
		})
	}
}

func TestSentScriptOppositeListener(t *testing.T) {
	l, k := replyFixture(t, `await insertOrAssignVariables({scratch:"drop"}); await triggerSlash("/echo drop");`+replyHandler)
	ctx := t.Context()
	if _, err := l.RunSentScript(ctx, k.card, k.chat, k.digest, k.reply); !errors.Is(err, errScriptStale) {
		t.Fatal("sent endpoint consumed the model receipt", err)
	}
	chat, err := l.SendOnly(k.card, k.chat, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.RunReplyScript(ctx, k.card, k.chat, k.digest, k.reply); !errors.Is(err, errScriptStale) {
		t.Fatal("model receipt survived a manual commit", err)
	}
	k = sentSelection(t, l, k.card, chat)
	for _, want := range []string{"tavern/script-no-sent-listener", "tavern/script-stale"} {
		got, err := l.RunSentScript(ctx, k.card, k.chat, k.digest, k.sent)
		if err == nil || err.Error() != want || got.Changed || len(got.Echoes) != 0 || savedLocal(t, l, k.card, k.chat).get("scratch") != "" {
			t.Fatal("failed listener escaped rollback or was reusable", err)
		}
	}
}

func TestSentScriptRecheck(t *testing.T) {
	for _, op := range []string{"open", "edit", "hidden", "reply", "narrate"} {
		t.Run(op, func(t *testing.T) {
			l, card, id := directorLibrary(t, rememberCard, "")
			addScript(t, l, card, id, sentHandler)
			chat, err := l.SendOnly(card, id, "committed")
			if err != nil {
				t.Fatal(err)
			}
			k := sentSelection(t, l, card, chat)
			in, err := l.scriptInput(t.Context(), k)
			if err != nil || !in.MessageSent || in.MessageReceived {
				t.Fatal("wrong invocation", err)
			}
			if _, err := l.scriptInput(t.Context(), k); !errors.Is(err, errScriptStale) {
				t.Fatal("two simultaneous claims", err)
			}
			switch op {
			case "open":
				chat, err = l.Open(card, id)
			case "edit":
				chat, err = l.Change(card, id, chat.Branches[len(chat.Branches)-1].Node, "edit", "different")
			case "hidden":
				path, e := l.path(card, id)
				if e != nil {
					t.Fatal(e)
				}
				doc, e := readTree(path)
				if e != nil {
					t.Fatal(e)
				}
				doc[doc.leaf()].Row["is_system"] = encoded(true)
				chat, err = Chat{}, save(path+".tree", encoded(doc))
			case "reply":
				rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
				chat = generateScriptReply(t, l, card, id)
			case "narrate":
				chat, err = l.Narrate(card, id, "another", nil)
			}
			if err != nil || (chat.ScriptSent != "") != (op == "narrate") || chat.ScriptSent == k.sent {
				t.Fatal("resurrected a sent offer", err)
			}
			out := scriptvm.Result{Variables: map[string]any{"sent": "stale"}, Echo: []string{"drop"}}
			got, err := l.publishScript(t.Context(), k, in.Variables, out)
			if !errors.Is(err, errScriptStale) || got.Changed || len(got.Echoes) != 0 || savedLocal(t, l, card, id).get("sent") != "" {
				t.Fatal("published a stale result", err)
			}
		})
	}
}

func TestSentScriptExcluded(t *testing.T) {
	check := func(chat Chat, err error) {
		t.Helper()
		if err != nil || chat.ScriptSent != "" || chat.ScriptReply != "" {
			t.Fatal("ineligible message authorized an event", err)
		}
	}
	l, card, id := directorLibrary(t, rememberCard, "")
	check(l.SendOnly(card, id, "no scripts"))
	addScript(t, l, card, id, sentHandler)
	check(l.Narrate(card, id, "  ", nil))
	check(l.New(card, "Guest", `{"chat_metadata":{"scriptSent":"fake"}}
{"is_user":true,"mes":"old","scriptSent":"fake","extra":{"scriptSent":"fake"}}`))
	protected, err := l.New(card, "Guest", `{"chat_metadata":{"dshgoSecretRuntime":{}}}`)
	if err != nil {
		t.Fatal(err)
	}
	check(l.SendOnly(card, protected.ID, "restricted"))
	group, host, chat := groupTurnFixture(t, "manual")
	addScript(t, group, host, chat.ID, sentHandler)
	check(group.Narrate(host, chat.ID, "group", nil))
	check(group.SendOnly(host, chat.ID, "member"))
}
