package tavern

import (
	"errors"
	"slices"
	"testing"
)

func TestCooperateScriptsReceipt(t *testing.T) {
	l, card, chat, d := listenerBatch(t,
		`eventOn("MESSAGE_SENT",async()=>{
		    const n=getVariables().n
		    await Promise.resolve()
		    await insertOrAssignVariables({seen:n})
		    await triggerSlash("/setinput candidate")
		   })`,
		`eventMakeFirst("MESSAGE_SENT",()=>replaceVariables({n:1}))
		   eventOnce("MESSAGE_SENT",async()=>{
		    if (getVariables().seen!==undefined) throw Error()
		    await triggerSlash("/echo "+getChatMessages(-1)[0].message)
		   })`)
	ctx := t.Context()
	review := func(digests []string) (ScriptListenersResult, error) {
		return l.CooperateScripts(ctx, card, chat.ID, digests, listenerPage, "", chat.ScriptSent)
	}
	for _, bad := range [][]string{nil, d[:1], {d[1], d[0]}, {d[0], d[0]}, {"other", d[1]}} {
		if _, err := review(bad); !errors.Is(err, errScriptStale) {
			t.Fatal("invalid review", err)
		}
	}
	if _, err := review(make([]string, 5)); err == nil || err.Error() != "tavern/script-limit" {
		t.Fatal("oversized review", err)
	}
	path, _ := l.path(card, chat.ID)
	before, _ := readTree(path)
	got, err := review(d)
	if err != nil || got.Chat == nil || got.Chat.ScriptSent != "" || len(got.Results) != 2 {
		t.Fatal("cooperative delivery", err)
	}
	for i, item := range got.Results {
		if item.Digest != d[i] || !item.Result.Changed || item.Retained || item.Skipped || item.Error != "" {
			t.Fatal("unexpected receipt at", i)
		}
	}
	draft := got.Results[0].Result.Input
	after, _ := readTree(path)
	if draft == nil || *draft != "candidate" || !slices.Equal(got.Results[1].Result.Echoes, []string{"start"}) ||
		after[0].Revision != before[0].Revision+1 || savedLocal(t, l, card, chat.ID).get("seen") != "1" {
		t.Fatal("receipt ownership or atomic write")
	}
	if _, err = l.ListenScripts(ctx, card, chat.ID, d, listenerPage, "", chat.ScriptSent, false); !errors.Is(err, errScriptStale) {
		t.Fatal("replayed as sequential", err)
	}
	next, err := l.SendOnly(card, chat.ID, "next")
	if err != nil || next.ScriptContinuation != "" || len(next.ScriptContinuations) > 0 || l.listener != nil {
		t.Fatal("one-shot state escaped", err)
	}
}

func TestCooperateScriptsDiscard(t *testing.T) {
	l, card, chat, d := listenerBatch(t,
		`eventOn("MESSAGE_SENT",async()=>{
		     await replaceVariables({tentative:1})
		     throw Error("private")
		   })`,
		`eventOn("MESSAGE_SENT",()=>{
		     if(getVariables().tentative) {
		       insertOrAssignVariables({derived:2})
		       triggerSlash("/setinput discard")
		     }
		   })`)
	ctx := t.Context()
	got, err := l.CooperateScripts(ctx, card, chat.ID, d, listenerPage, "", chat.ScriptSent)
	if err == nil || err.Error() != "tavern/script-failed" || got.Chat != nil || got.Results != nil || l.listener != nil {
		t.Fatal("exposed a failed review", err)
	}
	state := savedLocal(t, l, card, chat.ID)
	if state["tentative"] != nil || state["derived"] != nil {
		t.Fatal("a dependent write survived")
	}
	if _, err = l.RunSentScript(ctx, card, chat.ID, d[1], chat.ScriptSent); !errors.Is(err, errScriptStale) {
		t.Fatal("replayed after failure", err)
	}
}
