//go:build server && ohos

package main

import "testing"

func TestTavernShareScriptEvents(t *testing.T) {
	type obj = map[string]any
	v := openTavern(t)
	v.start("TavernCreateCard", "Courier", "", "")
	card := v.result("").(obj)["id"]
	v.start("TavernNewChat", card, "Guest")
	chat := v.result("").(obj)["id"]
	v.start("TavernImportGlobalScripts")
	v.stage("script", "events.json", []byte(`[
		{"type":"script","enabled":true,"content":"eventOn('MESSAGE_SENT', async () => { await eventEmit('changed', {n:1}); await triggerSlash('/echo ' + (getVariables().seen || 'local')) })"},
		{"type":"script","enabled":true,"content":"eventOn('MESSAGE_SENT', () => {}); eventOn('changed', async ({n}) => { const line = getChatMessages(-1)[0].message; await insertOrAssignVariables({seen:line + n}); await triggerSlash('/setinput ' + line); if (line === 'reject') throw Error('private') })"},
		{"type":"script","enabled":true,"content":"await triggerSlash('/echo ' + getVariables().seen)"}
	]`))
	v.result("")

	const method = "TavernShareScriptEvents"
	send := func(line string) (any, []any) {
		t.Helper()
		v.start("TavernSendOnly", card, chat, line)
		sent := v.result("").(obj)["scriptSent"]
		v.start("TavernChatScripts", card, chat)
		rows := v.result("").(obj)["scripts"].([]any)
		return sent, []any{rows[0].(obj)["digest"], rows[1].(obj)["digest"], rows[2].(obj)["digest"]}
	}
	sent, keys := send("unshared")
	v.start(method, card, chat, keys[:2], "page", "", sent, true)
	v.result("ohos/invalid-arguments")
	v.start("TavernCooperateScripts", card, chat, keys[:2], "page", "", sent)
	ordinary := v.result("").(obj)["results"].([]any)
	if ordinary[0].(obj)["result"].(obj)["echoes"].([]any)[0] != "local" || ordinary[1].(obj)["result"].(obj)["input"] != nil {
		t.Fatal("ordinary cooperation enabled event sharing")
	}
	sent, keys = send("accepted")
	v.start(method, card, chat, keys[:2], "page", "", sent)
	got := v.result("").(obj)
	rows := got["results"].([]any)
	if got["chat"].(obj)["id"] != chat || len(rows) != 2 || rows[0].(obj)["result"].(obj)["echoes"].([]any)[0] != "accepted1" ||
		rows[1].(obj)["result"].(obj)["input"] != "accepted" || rows[1].(obj)["retained"] != false {
		t.Fatal("custom event did not reach the reviewed script")
	}
	sent, keys = send("reject")
	v.start(method, card, chat, keys[:2], "page", "", sent)
	if v.result("tavern/script-failed") != nil {
		t.Fatal("failed event returned a preview")
	}
	v.start(method, card, chat, keys[:2], "page", "", sent)
	v.result("tavern/script-stale")
	v.start("TavernRunScript", card, chat, keys[2], "")
	if v.result("").(obj)["echoes"].([]any)[0] != "accepted1" {
		t.Fatal("failed event replaced saved variables")
	}
}
