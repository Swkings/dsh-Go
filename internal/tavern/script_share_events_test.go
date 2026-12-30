package tavern

import (
	"errors"
	"slices"
	"testing"
)

func TestShareScriptEvents(t *testing.T) {
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	l, card, chat, d := listenerBatch(t,
		`async function emit() {
		   await eventEmit("changed", {n:1})
		   await triggerSlash("/echo " + getVariables().seen)
		 }
		 eventOn("MESSAGE_SENT", emit)
		 eventOn("MESSAGE_RECEIVED", emit)`,
		`eventOn("MESSAGE_SENT", () => {})
		 eventOn("MESSAGE_RECEIVED", () => {})
		 eventOn("changed", async ({n}) => {
		   await Promise.resolve()
		   await insertOrAssignVariables({seen:(getVariables().seen || 0) + n})
		   await triggerSlash("/setinput " + getChatMessages(-1)[0].message)
		 })`,
		`eventOn("changed", () => { throw Error("unselected") })`)
	ctx := t.Context()
	review := func(keys []string) (ScriptListenersResult, error) {
		return l.ShareScriptEvents(ctx, card, chat.ID, keys, listenerPage, chat.ScriptReply, chat.ScriptSent)
	}
	for _, bad := range [][]string{d[:1], {d[0], d[0]}, {d[1], d[0]}, {d[0], "unknown"}} {
		if _, err := review(bad); !errors.Is(err, errScriptStale) {
			t.Fatal("invalid review", err)
		}
	}
	if _, err := review(make([]string, 5)); err == nil || err.Error() != "tavern/script-limit" {
		t.Fatal("oversized event review", err)
	}
	for i, want := range []string{"1", "2"} {
		if i == 1 {
			chat = generateScriptReply(t, l, card, chat.ID)
			d = listenerDigests(t, l, card, chat.ID)
		}
		got, err := review(d[:2])
		if err != nil || got.Chat == nil || len(got.Results) != 2 || l.listener != nil {
			t.Fatal("one-shot shared event failed", err)
		}
		a, b := got.Results[0], got.Results[1]
		if a.Digest != d[0] || b.Digest != d[1] || a.Retained || b.Retained ||
			!slices.Equal(a.Result.Echoes, []string{want}) || b.Result.Input == nil ||
			*b.Result.Input != chat.Messages[len(chat.Messages)-1].Content || savedLocal(t, l, card, chat.ID).get("seen") != want {
			t.Fatal("event, preview or shared write delivered to the wrong recipient", i)
		}
		if _, err := review(d[:2]); !errors.Is(err, errScriptStale) {
			t.Fatal("shared event replayed", err)
		}
	}
	next, err := l.SendOnly(card, chat.ID, "private")
	if err != nil || next.ScriptContinuation != "" || len(next.ScriptContinuations) != 0 {
		t.Fatal("shared listeners survived", err)
	}
	got, err := l.CooperateScripts(ctx, card, chat.ID, listenerDigests(t, l, card, chat.ID)[:2], listenerPage, "", next.ScriptSent)
	if err != nil || got.Chat != nil || len(got.Results) != 2 || got.Results[1].Result.Input != nil ||
		!slices.Equal(got.Results[0].Result.Echoes, []string{"2"}) {
		t.Fatal("ordinary cooperation inherited custom event access", err)
	}
}

func TestShareScriptEventsRollback(t *testing.T) {
	l, card, chat, d := listenerBatch(t,
		`eventOn("MESSAGE_SENT", async () => {
		   await replaceVariables({pending:1})
		   await triggerSlash("/echo discard")
		   await eventEmit("changed", {n:1})
		 })`,
		`eventOn("MESSAGE_SENT", () => {})
		 eventOn("changed", async ({n}) => {
		   await insertOrAssignVariables({derived:n})
		   await triggerSlash("/setinput discard")
		   throw Error("private")
		 })`)
	ctx := t.Context()
	got, err := l.ShareScriptEvents(ctx, card, chat.ID, d, listenerPage, "", chat.ScriptSent)
	if err == nil || err.Error() != "tavern/script-failed" || got.Results != nil || got.Chat != nil || l.listener != nil {
		t.Fatal("failed callback exposed a preview or retained its listener", err)
	}
	state := savedLocal(t, l, card, chat.ID)
	if state["pending"] != nil || state["derived"] != nil {
		t.Fatal("failed event committed variables")
	}
	if _, err := l.CooperateScripts(ctx, card, chat.ID, d, listenerPage, "", chat.ScriptSent); !errors.Is(err, errScriptStale) {
		t.Fatal("failed shared event replayed as ordinary cooperation", err)
	}
}
