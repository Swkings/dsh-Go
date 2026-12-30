package tavern

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

func TestScriptIdentityVisibleChat(t *testing.T) {
	const history = `{"user_name":"private-header","character_name":"old","chat_metadata":{"chatId":"private-source"}}
{"mes":"past","name":"Past","is_user":true}
{"mes":"hello","name":"Reader","is_user":true}
{"mes":"hidden","name":"private-hidden","is_system":true,"is_user":true}
{"mes":"reply","name":"Speaker"}`
	l, card, id := directorLibrary(t, `{"spec":"chara_card_v3","data":{"name":"Guide","nickname":"G","description":"private-card"}}`, history)
	key := addScript(t, l, card, id, `
		const ctx = TavernHelper.getContext()
		if (ctx !== SillyTavern || ctx.chatId !== ctx.getCurrentChatId() || name1 !== ctx.name1 ||
			name2 !== ctx.name2 || getCurrentCharacterName() !== name2 ||
			TavernHelper.getCurrentPersonaName() !== getCurrentPersonaName()) throw Error()
		if (typeof getCharData !== "undefined" || typeof getPersona !== "undefined" ||
			typeof getCurrentChatId !== "undefined" || typeof getCurrentCharacterId !== "undefined") throw Error()
		await triggerSlash("/echo " + [ctx.chatId, name1, name2, getCurrentPersonaName()].join("|"))
	`)
	run := func(want string) {
		t.Helper()
		in, err := l.scriptInput(t.Context(), key)
		if err != nil || bytes.Contains(encoded(in), []byte("private-")) {
			t.Fatal("unrelated metadata escaped the chat", err)
		}
		out, err := l.RunScript(t.Context(), card, id, key.digest, "")
		if err != nil || !slices.Equal(out.Echoes, []string{want}) {
			t.Fatal("wrong script identity", out, err)
		}
	}
	run(id + "|Reader|Guide|")
	if _, err := l.SetPrompts(card, id, PromptChoice{Persona: Persona{Name: "Current", Description: "private-persona"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.RunScript(t.Context(), card, id, key.digest, ""); !errors.Is(err, errScriptStale) {
		t.Fatal("accepted previous persona review", err)
	}
	list, err := l.ChatScripts(card, id, "")
	if err != nil {
		t.Fatal(err)
	}
	key.digest = list.Scripts[0].Digest
	run(id + "|Current|Guide|Current")
}

func TestScriptIdentityEmptyAndGroup(t *testing.T) {
	for _, history := range []string{"", "{}\n" + `{"mes":"hidden","name":"Secret","is_system":true}`} {
		l, card, id := directorLibrary(t, `{"name":"Guide"}`, history)
		key := addScript(t, l, card, id, `
			const ctx = getContext()
			if (ctx.getCurrentChatId() !== undefined || ctx.chatId !== undefined ||
				name1 !== "User" || getCurrentPersonaName() !== null || name2 !== "Guide") throw Error()
		`)
		if _, err := l.RunScript(t.Context(), card, id, key.digest, ""); err != nil {
			t.Fatal("a chat without visible messages has no script chat ID", err)
		}
	}
	g, host, group := groupTurnFixture(t, "manual")
	defer g.Close()
	if _, err := g.SendOnly(host, group.ID, "hello"); err != nil {
		t.Fatal(err)
	}
	k := addScript(t, g, host, group.ID, `
		if (getCurrentCharacterName() !== null || name2 !== undefined || getContext().name2 !== undefined) throw Error()
		await triggerSlash("/echo " + SillyTavern.chatId)
	`)
	out, err := g.RunScript(t.Context(), host, group.ID, k.digest, "")
	if err != nil || !slices.Equal(out.Echoes, []string{group.ID}) {
		t.Fatal("group used a host or speaker as the current character", out, err)
	}
}

func TestScriptIdentityRetained(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Bird"}`, "")
	addScript(t, l, card, id, `
		const ctx = getContext()
		let n = 0
		eventOn("MESSAGE_SENT", () => triggerSlash("/echo " + [ctx.chatId, name1, name2, ++n].join("|")))
	`)
	for i, suffix := range []string{"|1", "|2"} {
		line, err := l.SendOnly(card, id, "hello")
		if err != nil {
			t.Fatal(err)
		}
		result := listen(t, l, sentSelection(t, l, card, line), i > 0)
		if !result.Retained || !slices.Equal(result.Result.Echoes, []string{id + "|小王|Bird" + suffix}) {
			t.Fatal("missing identity on delivery", result)
		}
	}
	if err := l.UpdateCard(Card{ID: card, Name: "New"}); err != nil {
		t.Fatal(err)
	}
	if line, err := l.SendOnly(card, id, "hello"); err != nil || line.ScriptContinuation != "" {
		t.Fatal("continued listening after a character rename", err)
	}
}

func TestScriptIdentityPanel(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Bird","first_mes":"hello"}`, "")
	key := addScript(t, l, card, id, `
		const ctx = getContext()
		eventOnButton("Save", () => triggerSlash("/echo " + ctx.chatId + "|" + name2))
	`)
	panel, err := l.StartScriptPanel(t.Context(), card, id, key.digest, "page")
	if err != nil {
		t.Fatal(err)
	}
	next, err := l.PressScriptPanel(t.Context(), "page", panel.Receipt, "Save")
	if err != nil || !slices.Equal(next.Result.Echoes, []string{id + "|Bird"}) {
		t.Fatal("panel missed the reviewed identity", next, err)
	}
	if err := l.UpdateCard(Card{ID: card, Name: "New"}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.PressScriptPanel(t.Context(), "page", next.Receipt, "Save"); !errors.Is(err, errScriptStale) {
		t.Fatal("used a stale panel after a character rename", err)
	}
}

func TestScriptIdentityMigrated(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	defer l.Close()
	preview, err := l.Preview(t.Context(), legacyPromptFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	card, id := legacyID("card", "card"), legacyID("chat", "story")
	key := addScript(t, l, card, id, `
		await triggerSlash("/echo " + [SillyTavern.getCurrentChatId(), name1, name2].join("|"))
	`)
	out, err := l.RunScript(t.Context(), card, id, key.digest, "")
	if err != nil || !slices.Equal(out.Echoes, []string{id + "|Bound|风铃"}) {
		t.Fatal("expected the local chat ID and the imported persona and character names", out, err)
	}
}
