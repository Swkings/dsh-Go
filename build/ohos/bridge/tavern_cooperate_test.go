//go:build server && ohos

package main

import "testing"

func TestTavernCooperateScripts(t *testing.T) {
	type obj = map[string]any
	v := openTavern(t)
	v.start("TavernCreateCard", "Courier", "", "")
	card := v.result("").(obj)["id"]
	v.start("TavernNewChat", card, "Guest")
	chat := v.result("").(obj)["id"]
	v.start("TavernImportGlobalScripts")
	v.stage("script", "relay.json", []byte(`[
		{"type":"script","enabled":true,"content":"eventOn('MESSAGE_SENT', async () => { const before = getVariables().phase; await Promise.resolve(); await triggerSlash('/echo ' + before + '/' + getVariables().phase); await insertOrAssignVariables({saved: getChatMessages(-1)[0].message}) })"},
		{"type":"script","enabled":true,"content":"eventMakeFirst('MESSAGE_SENT', () => insertOrAssignVariables({phase:'early'})); eventOn('MESSAGE_SENT', async () => { await insertOrAssignVariables({phase:'late'}); await triggerSlash('/setinput preview') })"},
		{"type":"script","enabled":true,"content":"eventOn('MESSAGE_SENT', async () => { await Promise.resolve(); throw Error('private guest failure') })"},
		{"type":"script","enabled":true,"content":"await triggerSlash('/echo ' + getVariables().saved)"}
	]`))
	v.result("")

	const method = "TavernCooperateScripts"
	send := func(line string) (any, []string) {
		t.Helper()
		v.start("TavernSendOnly", card, chat, line)
		message := v.result("").(obj)
		if message["scriptContinuation"] != nil || message["scriptContinuations"] != nil {
			t.Fatal("one-shot authorization persisted into another turn")
		}
		v.start("TavernChatScripts", card, chat)
		var keys []string
		for _, s := range v.result("").(obj)["scripts"].([]any) {
			keys = append(keys, s.(obj)["digest"].(string))
		}
		return message["scriptSent"], keys
	}
	sent, keys := send("first")
	v.start(method, card, chat, keys[0], "page", "", sent)
	v.result("ohos/invalid-arguments")
	v.start(method, card, chat, keys[:2], "page", "", sent, false)
	v.result("ohos/invalid-arguments")
	v.start(method, card, chat, append(keys, keys[0]), "page", "", sent)
	v.result("tavern/script-limit")
	for _, bad := range [][]string{keys[:1], {keys[0], keys[0]}, {keys[1], keys[0]}} {
		v.start(method, card, chat, bad, "page", "", sent)
		v.result("tavern/script-stale")
	}
	v.start(method, card, chat, keys[:2], "page", sent, "")
	v.result("tavern/script-stale")
	v.start(method, card, chat, keys[:2], "page", "", sent)
	saved := v.result("").(obj)
	rows := saved["results"].([]any)
	if len(rows) != 2 || saved["chat"].(obj)["id"] != chat {
		t.Fatal("missing cooperative write receipt")
	}
	for i, row := range rows {
		item := row.(obj)
		if item["digest"] != keys[i] || item["retained"] != false || item["error"] != nil {
			t.Fatal("unexpected cooperative script order or lifetime")
		}
	}
	// The second script runs first, then its ordinary handler runs before the first script resumes.
	if rows[0].(obj)["result"].(obj)["echoes"].([]any)[0] != "early/late" ||
		rows[1].(obj)["result"].(obj)["input"] != "preview" {
		t.Fatal("callbacks were serialized or output was assigned to the wrong script")
	}
	v.start(method, card, chat, keys[:2], "page", "", sent)
	v.result("tavern/script-stale")

	sent, keys = send("second")
	v.start(method, card, chat, keys[:3], "page", "", sent)
	if v.result("tavern/script-failed") != nil {
		t.Fatal("failed group returned a private preview")
	}
	v.start(method, card, chat, keys[:2], "page", "", sent)
	v.result("tavern/script-stale")
	v.start("TavernRunScript", card, chat, keys[3], "")
	if v.result("").(obj)["echoes"].([]any)[0] != "first" {
		t.Fatal("failed group committed a sibling's tentative write")
	}
}
