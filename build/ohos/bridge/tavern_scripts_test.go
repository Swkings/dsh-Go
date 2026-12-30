//go:build server && ohos

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestTavernScriptDocuments(t *testing.T) {
	v := openTavern(t)
	v.start("TavernImportGlobalScripts")
	path := v.stage("script", "scripts.json", []byte(`[{"type":"script","name":"First","content":"throw Error('never run on import')"},{"type":"script","name":"Second","content":"void 0"}]`))
	if v.result("") != true {
		t.Fatal("missing import receipt")
	}
	removedInput(t, path)
	v.start("TavernGlobalScripts")
	items := v.result("").([]any)
	first := items[0].(map[string]any)
	if first["content"] != nil || first["name"] != "First" {
		t.Fatal("library listing must only include metadata")
	}
	a, b := first["id"].(string), items[1].(map[string]any)["id"].(string)
	v.start("TavernSetGlobalScriptEnabled", a, true)
	v.result("")
	v.start("TavernSetGlobalScriptOrder", "", []string{b, a})
	v.result("")
	v.start("TavernExportGlobalScripts", "")
	v.answer(v.next("export.cache"), v.cache)
	cmd := v.next("export.save")
	if cmd.Value == nil || *cmd.Value != "scripts.json" {
		t.Fatal("unexpected export name")
	}
	path = filepath.Join(v.cache, "dsh-document-export", *cmd.Value)
	data, err := os.ReadFile(path)
	var rows []struct {
		ID      string
		Enabled bool
	}
	if err != nil || json.Unmarshal(data, &rows) != nil || len(rows) != 2 || rows[0].ID != b || !rows[1].Enabled || !bytes.Contains(data, []byte("never run on import")) {
		t.Fatal("export lost script or order")
	}
	v.answer(cmd, "saved")
	if v.result("") != true {
		t.Fatal("missing export receipt")
	}
	v.start("TavernDeleteGlobalScript", a)
	v.result("")
	v.start("TavernExportGlobalScripts", a)
	v.result("tavern/unknown-script")
}

func TestTavernScriptInvocation(t *testing.T) {
	v := openTavern(t)
	v.start("TavernCreateCard", "Courier", "", "Welcome")
	card := v.result("").(map[string]any)["id"].(string)
	v.start("TavernNewChat", card, "Guest")
	chat := v.result("").(map[string]any)["id"].(string)
	v.start("TavernImportGlobalScripts")
	v.stage("script", "tool.json", []byte(`{"type":"script","enabled":true,"content":"await replaceVariables({flag:true}); await triggerSlash('/echo ' + getChatMessages(-1)[0].message)"}`))
	v.result("")
	v.start("TavernChatScripts", card, chat)
	rows := v.result("").(map[string]any)["scripts"].([]any)
	digest := rows[0].(map[string]any)["digest"].(string)
	v.start("TavernRunScript", card, chat, digest, "")
	result := v.result("").(map[string]any)
	if result["changed"] != true || result["echoes"].([]any)[0] != "Welcome" || result["input"] != nil {
		t.Fatal("script result not returned to ArkWeb")
	}
	v.start("TavernRunScript", card, chat, digest, "")
	v.result("tavern/script-stale")
}

func TestTavernScriptListener(t *testing.T) {
	v := openTavern(t)
	v.start("TavernCreateCard", "Courier", "", "")
	card := v.result("").(map[string]any)["id"].(string)
	v.start("TavernNewChat", card, "Guest")
	chat := v.result("").(map[string]any)["id"].(string)
	v.start("TavernImportGlobalScripts")
	v.stage("script", "event.json", []byte(`{"type":"script","enabled":true,"content":"let n=0; eventOn('MESSAGE_SENT', () => triggerSlash('/echo ' + ++n + getChatMessages(-1)[0].message))"}`))
	v.result("")
	for i, line := range []string{"A", "B", "C"} {
		v.start("TavernSendOnly", card, chat, line)
		message := v.result("").(map[string]any)
		v.start("TavernChatScripts", card, chat)
		candidates := v.result("").(map[string]any)["scripts"].([]any)
		digest := candidates[0].(map[string]any)["digest"]
		if (message["scriptContinuation"] == digest) != (i > 0) {
			t.Fatal("renewal scope")
		}
		if i == 2 {
			v.start("TavernCloseScriptListener", "view")
			v.result("")
		}
		v.start("TavernListenScript", card, chat, digest, "view", "", message["scriptSent"], i > 0)
		if i == 2 {
			v.result("tavern/script-stale")
			break
		}
		got := v.result("").(map[string]any)
		if got["retained"] != true || got["result"].(map[string]any)["echoes"].([]any)[0] != []string{"1A", "2B"}[i] {
			t.Fatal("ArkWeb confirmation did not continue listener")
		}
	}
}

func TestTavernScriptListeners(t *testing.T) {
	type obj = map[string]any
	v := openTavern(t)
	v.start("TavernCreateCard", "Courier", "", "")
	card := v.result("").(obj)["id"]
	v.start("TavernNewChat", card, "Guest")
	chat := v.result("").(obj)["id"]
	v.start("TavernImportGlobalScripts")
	v.stage("script", "events.json", []byte(`[
		{"type":"script","enabled":true,"content":"eventOnce('MESSAGE_SENT', () => triggerSlash('/echo once'))"},
		{"type":"script","enabled":true,"content":"let n=0; eventOn('MESSAGE_SENT', () => triggerSlash('/echo ' + ++n))"}
	]`))
	v.result("")
	v.start("TavernSendOnly", card, chat, "A")
	sent := v.result("").(obj)["scriptSent"]
	v.start("TavernChatScripts", card, chat)
	rows := v.result("").(obj)["scripts"].([]any)
	a, b := rows[0].(obj)["digest"], rows[1].(obj)["digest"]
	listen := func(digests any, token any, resume bool) {
		v.start("TavernListenScripts", card, chat, digests, "view", "", token, resume)
	}
	listen(a, sent, false)
	v.result("ohos/invalid-arguments")
	for _, invalid := range [][]any{nil, {}, {a, a}, {b, a}} {
		listen(invalid, sent, false)
		v.result("tavern/script-stale")
	}
	listen([]any{a, b}, sent, false)
	first := v.result("").(obj)["results"].([]any)
	if len(first) != 2 || first[0].(obj)["digest"] != a || first[0].(obj)["retained"] != false ||
		first[1].(obj)["digest"] != b || first[1].(obj)["retained"] != true {
		t.Fatal("unexpected ordered listener receipts")
	}
	listen([]any{a, b}, sent, false)
	v.result("tavern/script-stale")
	v.start("TavernSendOnly", card, chat, "B")
	next := v.result("").(obj)
	renewed := next["scriptContinuations"].([]any)
	if len(renewed) != 1 || renewed[0] == b || next["scriptContinuation"] != nil {
		t.Fatal("remaining group member became a single listener")
	}
	listen(renewed, next["scriptSent"], true)
	second := v.result("").(obj)["results"].([]any)
	if len(second) != 1 || second[0].(obj)["digest"] != renewed[0] ||
		second[0].(obj)["result"].(obj)["echoes"].([]any)[0] != "2" {
		t.Fatal("the remaining listener lost its state")
	}
}
