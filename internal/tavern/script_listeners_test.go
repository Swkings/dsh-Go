package tavern

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func listenerDigests(t *testing.T, l *Library, card, id string) []string {
	t.Helper()
	catalog, err := l.ChatScripts(card, id, "")
	if err != nil {
		t.Fatal(err)
	}
	var digests []string
	for _, s := range catalog.Scripts {
		digests = append(digests, s.Digest)
	}
	return digests
}

func TestScriptListenersOrderAndContinuation(t *testing.T) {
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	row := func(source string) scriptRow {
		return scriptRow{"id": "same", "type": "script", "enabled": true, "content": source}
	}
	ext := func(source string) scriptRow {
		return scriptRow{"TavernHelper_scripts": []scriptRow{row(source)}}
	}
	cardScript := ext(`eventOnce("MESSAGE_SENT", async () => {
		if (globalThis.privateState || getVariables().seen !== 1) throw Error()
		await triggerSlash("/setinput card")
	})`)
	l, card, id := directorLibrary(t, string(encoded(scriptRow{"name": "Bird", "extensions": cardScript})), "")
	global := row(`globalThis.privateState = true
	let n = 0
	eventOn("MESSAGE_SENT", async () => {
		await insertOrAssignVariables({count:++n})
		await triggerSlash("/setinput global"+n)
	})`)
	if _, err := l.ImportGlobalScripts(encoded(global)); err != nil {
		t.Fatal(err)
	}
	presetScript := ext(`eventOnce("MESSAGE_SENT", async () => {
		await insertOrAssignVariables({seen:getVariables().count})
	})
	eventOnce("MESSAGE_RECEIVED", async () => {
		await triggerSlash("/echo " + getChatMessages(-1)[0].message)
	})`)
	preset, err := l.ImportPreset("Demo", encoded(scriptRow{"main_prompt": "base", "extensions": presetScript}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.SetPrompts(card, id, PromptChoice{PresetID: preset.ID}); err != nil {
		t.Fatal(err)
	}
	first, err := l.SendOnly(card, id, "first")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	d := listenerDigests(t, l, card, id)
	if len(d) != 3 {
		t.Fatal("missing scopes")
	}
	for _, bad := range [][]string{nil, {d[1], d[0]}, {d[0], d[0]}, {d[0], "unknown"}} {
		if _, err := l.ListenScripts(ctx, card, id, bad, listenerPage, "", first.ScriptSent, false); !errors.Is(err, errScriptStale) {
			t.Fatal("accepted an incomplete or unordered review", err)
		}
	}
	if _, err := l.ListenScripts(ctx, card, id, make([]string, 5), listenerPage, "", first.ScriptSent, false); err == nil || err.Error() != "tavern/script-limit" {
		t.Fatal("review was trimmed or exceeded the guest memory budget")
	}
	path, _ := l.path(card, id)
	before, _ := readTree(path)
	got, err := l.ListenScripts(ctx, card, id, d, listenerPage, "", first.ScriptSent, false)
	if err != nil || len(got.Results) != 3 || got.Chat == nil || got.Chat.ScriptSent != "" {
		t.Fatal("first delivery", err)
	}
	for i, item := range got.Results {
		if item.Digest != d[i] || item.Error != "" || item.Skipped || item.Retained != (i != 2) || item.Result.Changed != (i != 2) {
			t.Fatal("wrong result, order or listener lifetime", i, item.Error)
		}
	}
	a, b := got.Results[0].Result.Input, got.Results[2].Result.Input
	after, _ := readTree(path)
	if a == nil || *a != "global1" || b == nil || *b != "card" || after[0].Revision != before[0].Revision+1 || savedLocal(t, l, card, id).get("seen") != "1" {
		t.Fatal("lost independent drafts or did not commit variables together")
	}
	if _, err := l.RunSentScript(ctx, card, id, d[0], first.ScriptSent); !errors.Is(err, errScriptStale) {
		t.Fatal("review replayed through single selection")
	}

	next := generateScriptReply(t, l, card, id)
	d = next.ScriptContinuations
	if next.ScriptContinuation != "" || !slices.Equal(d, listenerDigests(t, l, card, id)[:2]) {
		t.Fatal("wrong retained members")
	}
	for _, bad := range [][]string{d[:1], {d[1], d[0]}, listenerDigests(t, l, card, id)} {
		if _, err := l.ListenScripts(ctx, card, id, bad, listenerPage, next.ScriptReply, "", true); !errors.Is(err, errScriptStale) {
			t.Fatal("changed the reviewed group during continuation", err)
		}
	}
	got, err = l.ListenScripts(ctx, card, id, d, listenerPage, next.ScriptReply, "", true)
	if err != nil || len(got.Results) != 2 || !got.Results[0].Retained || !got.Results[0].Skipped || got.Results[1].Retained ||
		!slices.Equal(got.Results[1].Result.Echoes, []string{"landed"}) || got.Chat != nil {
		t.Fatal("did not skip the sent-only guest or retire the one-shot guest", err)
	}
	quiet := generateScriptReply(t, l, card, id)
	got, err = l.ListenScripts(ctx, card, id, quiet.ScriptContinuations, listenerPage, quiet.ScriptReply, "", true)
	if err != nil || len(got.Results) != 1 || !got.Results[0].Skipped || !got.Results[0].Retained || got.Chat != nil {
		t.Fatal("unrelated message retired the last guest", err)
	}
	last, err := l.SendOnly(card, id, "again")
	if err != nil || len(last.ScriptContinuations) != 1 || last.ScriptContinuation != "" {
		t.Fatal("group changed into a single listener", err)
	}
	if _, err := l.ListenScript(ctx, card, id, last.ScriptContinuations[0], listenerPage, "", last.ScriptSent, true); !errors.Is(err, errScriptStale) {
		t.Fatal("single-select inherited the group's interpreter")
	}
	got, err = l.ListenScripts(ctx, card, id, last.ScriptContinuations, listenerPage, "", last.ScriptSent, true)
	if err != nil || len(got.Results) != 1 || !got.Results[0].Retained || savedLocal(t, l, card, id).get("count") != "2" {
		t.Fatal("skipped callback ran or lost its closure", err)
	}
}

func listenerBatch(t *testing.T, sources ...string) (*Library, string, Chat, []string) {
	t.Helper()
	l, card, id := directorLibrary(t, rememberCard, "")
	var rows []scriptRow
	for i, source := range sources {
		rows = append(rows, scriptRow{"id": string(rune('a' + i)), "type": "script", "enabled": true, "content": source})
	}
	if _, err := l.ImportGlobalScripts(encoded(rows)); err != nil {
		t.Fatal(err)
	}
	chat, err := l.SendOnly(card, id, "start")
	if err != nil {
		t.Fatal(err)
	}
	return l, card, chat, listenerDigests(t, l, card, id)
}

func TestScriptListenersIsolateFailure(t *testing.T) {
	l, card, chat, d := listenerBatch(t,
		`let n=0; eventOn("MESSAGE_SENT", async () => {await replaceVariables({step:++n})})`,
		`eventOn("MESSAGE_SENT", async () => {
			await replaceVariables({step:99})
			await triggerSlash("/setinput discard")
			await triggerSlash("/echo discard")
			throw Error("private")
		})`,
		`await replaceVariables({step:100}); eventOn("MESSAGE_RECEIVED",()=>{})`,
		`eventOn("MESSAGE_SENT", async () => {await insertOrAssignVariables({seen:getVariables().step})})`)
	ctx := t.Context()
	got, err := l.ListenScripts(ctx, card, chat.ID, d, listenerPage, "", chat.ScriptSent, false)
	if err != nil || len(got.Results) != 4 || got.Chat == nil || savedLocal(t, l, card, chat.ID).get("seen") != "1" {
		t.Fatal("a failed script discarded or replaced successful state", err)
	}
	for i, code := range []string{"tavern/script-failed", "tavern/script-no-sent-listener"} {
		item := got.Results[i+1]
		if item.Error != code || item.Skipped || item.Retained || item.Result.Changed || item.Result.Input != nil || len(item.Result.Echoes) != 0 {
			t.Fatal("exposed partial results or a guest exception", i)
		}
	}
	next, err := l.SendOnly(card, chat.ID, "next")
	d = listenerDigests(t, l, card, chat.ID)
	if err != nil || !slices.Equal(next.ScriptContinuations, []string{d[0], d[3]}) {
		t.Fatal("failed guests survived", err)
	}
	got, err = l.ListenScripts(ctx, card, chat.ID, next.ScriptContinuations, listenerPage, "", next.ScriptSent, true)
	if err != nil || len(got.Results) != 2 || savedLocal(t, l, card, chat.ID).get("seen") != "2" {
		t.Fatal("the successful guests did not continue together", err)
	}
}

func TestScriptListenersTimeout(t *testing.T) {
	l, card, chat, d := listenerBatch(t,
		`eventOn("MESSAGE_SENT",async()=>{await replaceVariables({bad:true}); for(;;){}})`,
		`eventOn("MESSAGE_SENT",async()=>{await insertOrAssignVariables({ok:true})})`)
	ctx := t.Context()
	got, err := l.ListenScripts(ctx, card, chat.ID, d, listenerPage, "", chat.ScriptSent, false)
	if err != nil || len(got.Results) != 2 || got.Results[0].Error != "tavern/script-timeout" || !got.Results[1].Retained {
		t.Fatal("guest timeout did not stay local", err)
	}
	if vars := savedLocal(t, l, card, chat.ID); vars["bad"] != nil || vars["ok"] != true {
		t.Fatal("guest timeout leaked writes or blocked later work")
	}
}

func TestScriptListenersRecheckBeforePublish(t *testing.T) {
	l, card, chat, d := listenerBatch(t,
		`eventOn("MESSAGE_SENT",async()=>{await replaceVariables({bad:true})})`,
		`eventOn("MESSAGE_SENT",async()=>{await triggerSlash("/setinput discard")})`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	request := &activeScriptListener{
		id: listenerPage, multi: true, digests: d,
		key: scriptSelection{card: card, chat: chat.ID, sent: chat.ScriptSent},
	}
	p, in, err := l.beginListener(ctx, cancel, request, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := p.dispatch(ctx, in)
	if err != nil || turn.after["bad"] != true || turn.items[1].Result.Input == nil {
		t.Fatal("guest state unavailable", err)
	}
	cancel()
	l.mu.Lock()
	p.cancel = nil
	got, err := l.finishListener(ctx, p, turn, nil)
	l.mu.Unlock()
	if !errors.Is(err, context.Canceled) || got.Chat != nil || len(got.Results) != 0 || savedLocal(t, l, card, chat.ID)["bad"] != nil {
		t.Fatal("cancelled review committed results", err)
	}
	// The message is still valid but one owner has changed outside the
	// Library. Neither the other owner's variables nor drafts may escape.
	other := &Library{dir: l.dir}
	if err := other.DeleteGlobalScript("b"); err != nil {
		t.Fatal(err)
	}
	l.mu.Lock()
	got, err = l.finishListener(t.Context(), p, turn, nil)
	l.mu.Unlock()
	if !errors.Is(err, errScriptStale) || got.Chat != nil || len(got.Results) != 0 || savedLocal(t, l, card, chat.ID)["bad"] != nil {
		t.Fatal("partially published a stale review", err)
	}
}
