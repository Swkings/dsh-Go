package tavern

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

const listenerPage = "current-review-page"
const bothEvents = `let n = 0
$(async function() {
	await triggerSlash("/echo ready")
	const receive = async () => {
		await triggerSlash("/echo " + ++n + " " + getChatMessages(-1)[0].message)
		await insertOrAssignVariables({round:n})
	}
	eventOn("MESSAGE_RECEIVED", receive)
	eventOnce("MESSAGE_SENT", receive)
})`

func listen(t *testing.T, l *Library, k scriptSelection, resume bool) ScriptListenerResult {
	t.Helper()
	got, err := l.ListenScript(t.Context(), k.card, k.chat, k.digest, listenerPage, k.reply, k.sent, resume)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestScriptListenerConsecutiveReviews(t *testing.T) {
	l, k := replyFixture(t, bothEvents)
	defer l.Close()
	ctx := t.Context()
	first := listen(t, l, k, false)
	if !first.Retained || !first.Result.Changed || first.Chat == nil || first.Chat.ScriptReply != "" ||
		!slices.Equal(first.Result.Echoes, []string{"ready", "1 landed"}) {
		t.Fatal("first event did not consume its receipt")
	}
	if _, err := l.RunReplyScript(ctx, k.card, k.chat, k.digest, k.reply); !errors.Is(err, errScriptStale) {
		t.Fatal("double delivery")
	}
	line, err := l.SendOnly(k.card, k.chat, "second {{getvar::round}}")
	if err != nil {
		t.Fatal(err)
	}
	s := sentSelection(t, l, k.card, line)
	if line.ScriptContinuation != s.digest || savedLocal(t, l, k.card, k.chat).get("round") != "1" {
		t.Fatal("delivery ran before confirmation or failed to preserve the listener")
	}
	for _, bad := range []struct {
		id, digest, reply, sent string
		resume                  bool
	}{
		{"other-view", s.digest, "", s.sent, true},
		{listenerPage, s.digest, "", s.sent, false},
		{listenerPage, s.digest, s.sent, "", true},
		{listenerPage, s.digest, k.reply, s.sent, true},
		{listenerPage, k.digest, "", s.sent, true},
	} {
		if _, err := l.ListenScript(ctx, s.card, s.chat, bad.digest, bad.id, bad.reply, bad.sent, bad.resume); !errors.Is(err, errScriptStale) {
			t.Fatal("wrong receipt accepted", err)
		}
	}
	if err := l.CloseScriptListener("old-page"); err != nil {
		t.Fatal(err)
	}
	second := listen(t, l, s, true)
	if !second.Retained || !slices.Equal(second.Result.Echoes, []string{"2 second 1"}) {
		t.Fatal("wrong branch or script restarted")
	}
	reply := generateScriptReply(t, l, k.card, k.chat)
	k.digest, k.reply = reply.ScriptContinuation, reply.ScriptReply
	third := listen(t, l, k, true)
	if !slices.Equal(third.Result.Echoes, []string{"3 landed"}) {
		t.Fatal("counter reset")
	}
	last, err := l.Narrate(k.card, k.chat, "once listener removed", nil)
	if err != nil || last.ScriptContinuation != "" || l.listener != nil || last.ScriptSent == "" {
		t.Fatal("once listener was rearmed", err)
	}
	path, _ := l.path(k.card, k.chat)
	branch, err := os.ReadFile(path + ".tree")
	if err != nil {
		t.Fatal(err)
	}
	exported, err := l.Export(k.card, k.chat)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{listenerPage, k.reply, k.digest, s.sent, s.digest} {
		if bytes.Contains(branch, []byte(private)) || bytes.Contains(exported, []byte(private)) {
			t.Fatal("listener metadata persisted")
		}
	}
}

func TestScriptListenerRetirement(t *testing.T) {
	for _, op := range []string{"close", "once", "hide", "skip", "reload", "branch", "edit", "ordinary", "failure", "disable", "protect", "unsupported"} {
		t.Run(op, func(t *testing.T) {
			source := `let n=0; eventOn("MESSAGE_SENT", async () => {
				await replaceVariables({count:++n})
				if (n>1) throw Error("discard")
			})`
			if op == "once" {
				source = `eventOnce("MESSAGE_SENT",()=>{});eventOnButton("Save",()=>{})`
			}
			if op == "unsupported" {
				source = replyHandler
			}
			l, card, id := directorLibrary(t, rememberCard, "")
			defer l.Close()
			addScript(t, l, card, id, source)
			send := func() Chat {
				line, err := l.SendOnly(card, id, "review")
				if err != nil {
					t.Fatal(err)
				}
				return line
			}
			first := sentSelection(t, l, card, send())
			if op == "unsupported" {
				_, err := l.ListenScript(t.Context(), card, id, first.digest, listenerPage, "", first.sent, false)
				if err == nil || err.Error() != "tavern/script-no-sent-listener" || l.listener != nil {
					t.Fatal("missing sent handler", err)
				}
				if _, err = l.RunSentScript(t.Context(), card, id, first.digest, first.sent); !errors.Is(err, errScriptStale) {
					t.Fatal("failure did not consume review")
				}
				return
			}
			result := listen(t, l, first, false)
			if op == "once" {
				if result.Retained || l.listener != nil {
					t.Fatal("kept a guest with no message listeners")
				}
				return
			}
			if !result.Retained {
				t.Fatal("missing listener")
			}
			next := send()
			k := sentSelection(t, l, card, next)
			target := next.Branches[len(next.Branches)-1].Node
			var err error
			want := "tavern/script-stale"
			switch op {
			case "close":
				err = l.CloseScriptListener(listenerPage)
			case "hide":
				_, err = l.SetHidden(card, id, target, true)
			case "skip":
				if send().ScriptContinuation != "" {
					t.Fatal("skipped review still active")
				}
			case "reload":
				_, err = l.Open(card, id)
			case "edit", "branch":
				_, err = l.Change(card, id, target, op, "other context")
			case "ordinary":
				_, err = l.RunSentScript(t.Context(), card, id, k.digest, k.sent)
			case "failure":
				want = "tavern/script-failed"
			case "disable":
				_, err = l.SetGlobalScriptEnabled("test", false)
			case "protect":
				addBound(t, l, PackTarget{Kind: "global"}, directorEveryPack(t, l, "guard", `{"director":{"secretSlots":{}}}`))
				want = "tavern/script-protected"
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := l.ListenScript(t.Context(), card, id, k.digest, listenerPage, "", k.sent, true)
			if err == nil || err.Error() != want || got.Retained || got.Result.Changed || l.listener != nil {
				t.Fatal("retired guest reused", err)
			}
			if op == "failure" && savedLocal(t, l, card, id).get("count") != "1" {
				t.Fatal("failed callback committed")
			}
		})
	}
}

func TestScriptListenerCloseDuringCall(t *testing.T) {
	l, k := replyFixture(t, `eventOn("MESSAGE_RECEIVED",async()=>{await replaceVariables({bad:true}); for(;;){} })`)
	ctx := t.Context()
	done := make(chan error, 1)
	go func() {
		_, err := l.ListenScript(ctx, k.card, k.chat, k.digest, listenerPage, k.reply, "", false)
		done <- err
	}()
	for {
		l.mu.Lock()
		busy := l.listener != nil && l.listener.cancel != nil
		l.mu.Unlock()
		if busy {
			break
		}
		select {
		case err := <-done:
			t.Fatal("ended before cancellation", err)
		case <-time.After(time.Millisecond):
		}
	}
	if _, err := l.RunReplyScript(ctx, k.card, k.chat, k.digest, k.reply); !errors.Is(err, errScriptStale) {
		t.Fatal("concurrent delivery")
	}
	if err := l.CloseScriptListener(listenerPage); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, errScriptStale) || savedLocal(t, l, k.card, k.chat)["bad"] != nil {
		t.Fatal("cancelled callback committed", err)
	}
}

func TestScriptListenerSourceAndCommitGuard(t *testing.T) {
	const handler = `eventOn("MESSAGE_SENT",async()=>{
		if(getLastMessageId()===1) await replaceVariables({bad:true})
		await triggerSlash("/setinput proposal")
	})`
	row := scriptRow{"id": "same", "type": "script", "enabled": true, "content": handler}
	cardFile := encoded(scriptRow{"name": "Bird", "extensions": scriptRow{"TavernHelper_scripts": []any{row}}})
	l, card, id := directorLibrary(t, string(cardFile), "")
	defer l.Close()
	if _, err := l.ImportGlobalScripts(encoded(row)); err != nil {
		t.Fatal(err)
	}
	line := func() (Chat, []Script) {
		next, err := l.SendOnly(card, id, "sample")
		if err != nil {
			t.Fatal(err)
		}
		list, err := l.ChatScripts(card, id, "")
		if err != nil || len(list.Scripts) != 2 {
			t.Fatal("script owners", err)
		}
		return next, list.Scripts
	}
	first, items := line()
	k := scriptSelection{card: card, chat: id, digest: items[0].Digest, sent: first.ScriptSent}
	if !listen(t, l, k, false).Retained {
		t.Fatal("listener not retained")
	}
	second, items := line()
	if second.ScriptContinuation != items[0].Digest || items[0].Source == items[1].Source || items[0].ID != items[1].ID {
		t.Fatal("script identity crossed owners")
	}
	if _, err := l.ListenScript(t.Context(), card, id, items[1].Digest, listenerPage, "", second.ScriptSent, true); !errors.Is(err, errScriptStale) {
		t.Fatal("other owner resumed the same code")
	}
	request := &activeScriptListener{
		id: listenerPage, digests: []string{second.ScriptContinuation},
		key: scriptSelection{card: card, chat: id, sent: second.ScriptSent},
	}
	p, in, err := l.beginListener(t.Context(), func() {}, request, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.dispatch(t.Context(), in)
	if err != nil || out.items[0].Result.Input == nil || out.after["bad"] != true {
		t.Fatal("uncommitted result", err)
	}
	addBound(t, l, PackTarget{Kind: "global"}, directorEveryPack(t, l, "guard", `{"director":{"secretSlots":{}}}`))
	l.mu.Lock()
	p.cancel = nil
	got, err := l.finishListener(t.Context(), p, out, nil)
	l.mu.Unlock()
	if !errors.Is(err, errScriptProtected) || len(got.Results) != 0 || savedLocal(t, l, card, id)["bad"] != nil {
		t.Fatal("returned or saved a result after protection changed", err)
	}
}
