package tavern

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

const scriptAnswer = `{"choices":[{"message":{"role":"assistant","content":"landed"},"finish_reason":"stop"}]}`
const replyHandler = `eventOn(tavern_events.MESSAGE_RECEIVED, async function(){
 if(arguments.length !== 0) throw Error()
 const text=getChatMessages(-1)[0].message
 await triggerSlash("/echo " + text)
 await insertOrAssignVariables({landed:text})
})`

func generateScriptReply(t *testing.T, l *Library, card, id string) Chat {
	t.Helper()
	channel := Channel{Endpoint: "https://example.invalid", Model: "fake"}
	chat, err := l.Generate(t.Context(), card, id, "question", channel, Channel{}, func(string) {})
	if err != nil || chat.Messages[len(chat.Messages)-1].Content != "landed" {
		t.Fatal("missing committed answer", err)
	}
	return chat
}

func replyFixture(t *testing.T, source string) (*Library, scriptSelection) {
	t.Helper()
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	l, card, id := directorLibrary(t, rememberCard, "")
	key := addScript(t, l, card, id, source)
	chat := generateScriptReply(t, l, card, id)
	catalog, err := l.ChatScripts(card, id, "")
	if err != nil || chat.ScriptReply == "" || len(catalog.Scripts) != 1 || !catalog.Scripts[0].ReplyAvailable || catalog.Scripts[0].Digest == key.digest {
		t.Fatal("review not tied to committed branch", err)
	}
	key.digest, key.reply = catalog.Scripts[0].Digest, chat.ScriptReply
	return l, key
}

func TestReplyScriptOneReview(t *testing.T) {
	l, k := replyFixture(t, replyHandler)
	ctx := t.Context()
	if savedLocal(t, l, k.card, k.chat).get("landed") != "" {
		t.Fatal("automatically ran enabled script")
	}
	for _, invalid := range []scriptSelection{
		{card: k.card, chat: k.chat, digest: k.digest},
		{card: k.card, chat: k.chat, digest: k.digest, reply: "3"},
		{card: k.card, chat: "other", digest: k.digest, reply: k.reply},
		{card: k.card, chat: k.chat, digest: "other", reply: k.reply},
	} {
		if _, err := l.RunReplyScript(ctx, invalid.card, invalid.chat, invalid.digest, invalid.reply); !errors.Is(err, errScriptStale) {
			t.Fatal("invalid review", err)
		}
	}
	if out, err := l.RunScript(ctx, k.card, k.chat, k.digest, ""); err != nil || out.Changed || len(out.Echoes) > 0 {
		t.Fatal("ordinary action dispatched event", err)
	}
	got, err := l.RunReplyScript(ctx, k.card, k.chat, k.digest, k.reply)
	if err != nil || !got.Changed || len(got.Echoes) != 1 || got.Echoes[0] != "landed" || savedLocal(t, l, k.card, k.chat).get("landed") != "landed" {
		t.Fatal("failed to run reviewed event", err)
	}
	if _, err = l.RunReplyScript(ctx, k.card, k.chat, k.digest, k.reply); !errors.Is(err, errScriptStale) {
		t.Fatal("replayed receipt", err)
	}
	path, err := l.path(k.card, k.chat)
	if err != nil {
		t.Fatal(err)
	}
	branch, err := os.ReadFile(path + ".tree")
	if err != nil {
		t.Fatal(err)
	}
	exported, err := l.Export(k.card, k.chat)
	if err != nil || bytes.Contains(branch, []byte(k.reply)) || bytes.Contains(exported, []byte(k.reply)) {
		t.Fatal("receipt persisted", err)
	}
}

func TestReplyScriptClaimAndRecheck(t *testing.T) {
	for _, op := range []string{"reopen", "switch", "edit", "branch", "disable", "turn"} {
		t.Run(op, func(t *testing.T) {
			l, k := replyFixture(t, replyHandler)
			ctx := t.Context()
			in, err := l.scriptInput(ctx, k)
			if err != nil || !in.MessageReceived {
				t.Fatal("failed to claim", err)
			}
			if _, err := l.scriptInput(ctx, k); !errors.Is(err, errScriptStale) {
				t.Fatal("second claim while running", err)
			}
			switch op {
			case "reopen":
				var reopened Chat
				reopened, err = l.Open(k.card, k.chat)
				if reopened.ScriptReply != "" {
					t.Fatal("receipt recovered from history")
				}
			case "switch":
				_, err = l.New(k.card, "A", "")
			case "edit", "branch":
				_, err = l.Change(k.card, k.chat, 3, op, "replaced")
			case "disable":
				c, e := l.ChatScripts(k.card, k.chat, "")
				if e != nil {
					t.Fatal(e)
				}
				_, err = l.SetGlobalScriptEnabled(c.Scripts[0].ID, false)
			case "turn":
				generateScriptReply(t, l, k.card, k.chat)
			}
			if err != nil {
				t.Fatal(err)
			}
			out := scriptvm.Result{Variables: map[string]any{"landed": "stale"}, Echo: []string{"old"}}
			got, err := l.publishScript(ctx, k, in.Variables, out)
			if !errors.Is(err, errScriptStale) || got.Changed || len(got.Echoes) > 0 || savedLocal(t, l, k.card, k.chat).get("landed") != "" {
				t.Fatal("stale result escaped", err)
			}
		})
	}
}

func TestReplyScriptFailedListenerConsumes(t *testing.T) {
	l, k := replyFixture(t, `await insertOrAssignVariables({landed:1});eventOn("MESSAGE_RECEIVED",async()=>{throw Error()})`)
	for _, want := range []string{"tavern/script-failed", "tavern/script-stale"} {
		_, err := l.RunReplyScript(t.Context(), k.card, k.chat, k.digest, k.reply)
		if err == nil || err.Error() != want {
			t.Fatal("failed listener reused", err)
		}
	}
	if savedLocal(t, l, k.card, k.chat).get("landed") != "" {
		t.Fatal("partial update escaped")
	}
}

func TestReplyScriptOnlyCommittedTurn(t *testing.T) {
	const embedded = `{"spec":"chara_card_v2","data":{"name":"Bird","extensions":{"tavern_helper":{"scripts":[{"id":"s","enabled":true,"content":"eventOn('MESSAGE_RECEIVED',()=>{})"}]}}}}`
	for _, op := range []string{"plain", "broken", "embedded", "late", "protected"} {
		t.Run(op, func(t *testing.T) {
			raw, history := rememberCard, ""
			if op == "embedded" {
				raw = embedded
			}
			if op == "protected" {
				history = `{"chat_metadata":{"dshgoSecretRuntime":{}}}`
			}
			l, card, id := directorLibrary(t, raw, history)
			if op == "broken" {
				if err := os.WriteFile(filepath.Join(l.dir, scriptsFile), []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if op == "late" || op == "protected" {
				addScript(t, l, card, id, replyHandler)
			}
			rememberExchange(t, func(string) (string, string) {
				if op == "late" {
					if _, err := l.Open(card, id); err != nil {
						t.Fatal(err)
					}
				}
				return scriptAnswer, "application/json"
			})
			chat := generateScriptReply(t, l, card, id)
			if (chat.ScriptReply != "") != (op == "embedded") {
				t.Fatal("unexpected offer")
			}
		})
	}
}

func TestReplyScriptExcludedPaths(t *testing.T) {
	ctx := t.Context()
	model := Channel{Endpoint: "https://example.invalid", Model: "fake"}
	emit := func(string) {}
	check := func(got Chat, err error) {
		t.Helper()
		if err != nil || got.ScriptReply != "" {
			t.Fatal("non-ordinary reply received authority", err)
		}
	}
	l, k := replyFixture(t, replyHandler)
	check(l.Regenerate(ctx, k.card, k.chat, 3, model, Channel{}, emit))
	check(l.ContinueReply(ctx, k.card, k.chat, 4, model, Channel{}, emit))
	check(l.SendOnly(k.card, k.chat, "manual"))
	check(l.Narrate(k.card, k.chat, "manual", nil))
	check(l.New(k.card, "A", `{"chat_metadata":{"scriptReply":"fake"}}
{"name":"Bird","mes":"old","scriptReply":"fake","extra":{"scriptReply":"fake"}}`))
	if _, err := l.RunReplyScript(ctx, k.card, k.chat, k.digest, k.reply); !errors.Is(err, errScriptStale) {
		t.Fatal("resurrected original", err)
	}
	group, host, chat := groupTurnFixture(t, "manual")
	addScript(t, group, host, chat.ID, replyHandler)
	check(group.GroupSend(ctx, host, chat.ID, "turn", chat.Group.Members[0].CharacterID, model, Channel{}, func(GroupProgress) {}))
}

func TestReplyScriptUnfinishedStream(t *testing.T) {
	l, k := replyFixture(t, replyHandler)
	rememberExchange(t, func(string) (string, string) {
		return "data: " + `{"choices":[{"delta":{"content":"draft"}}]}` + "\n\n", "text/event-stream"
	})
	var preview string
	got, err := l.Generate(t.Context(), k.card, k.chat, "question", Channel{Endpoint: "https://example.invalid", Model: "fake"}, Channel{}, func(text string) { preview += text })
	if err == nil || got.ScriptReply != "" || preview != "draft" {
		t.Fatal("partial stream treated as committed answer", err)
	}
	if _, err = l.RunReplyScript(t.Context(), k.card, k.chat, k.digest, k.reply); !errors.Is(err, errScriptStale) {
		t.Fatal("previous receipt survived new turn", err)
	}
}

func TestReplyScriptSingleScopePerAnswer(t *testing.T) {
	const cardJSON = `{"spec":"chara_card_v3","data":{"name":"Bird","extensions":{"TavernHelper_scripts":[{"id":"s","enabled":true,"content":"eventOn('MESSAGE_RECEIVED',()=>triggerSlash('/echo card'))"}]}}}`
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	l, card, id := directorLibrary(t, cardJSON, "")
	p, err := l.ImportPreset("Demo", []byte(`{"main_prompt":"ordinary","extensions":{"TavernHelper_scripts":[{"id":"s","enabled":true,"content":"eventOn('MESSAGE_RECEIVED',()=>triggerSlash('/echo preset'))"}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.SetPrompts(card, id, PromptChoice{PresetID: p.ID}); err != nil {
		t.Fatal(err)
	}
	chat := generateScriptReply(t, l, card, id)
	c, err := l.ChatScripts(card, id, "")
	if err != nil || len(c.Scripts) != 2 || !c.Scripts[0].ReplyAvailable || !c.Scripts[1].ReplyAvailable {
		t.Fatal("scope selection", err)
	}
	out, err := l.RunReplyScript(t.Context(), card, id, c.Scripts[0].Digest, chat.ScriptReply)
	if err != nil || len(out.Echoes) != 1 || out.Echoes[0] != "preset" || out.Changed {
		t.Fatal("mixed scopes", err)
	}
	if _, err = l.RunReplyScript(t.Context(), card, id, c.Scripts[1].Digest, chat.ScriptReply); !errors.Is(err, errScriptStale) {
		t.Fatal("second source reused read-only result", err)
	}
}
