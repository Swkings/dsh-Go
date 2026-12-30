package tavern

import (
	"errors"
	"slices"
	"testing"
)

func TestGroupScriptManualMessage(t *testing.T) {
	g, host, chat := groupTurnFixture(t, "manual")
	defer g.Close()
	addScript(t, g, host, chat.ID, sentHandler)
	for _, action := range []string{"line", "narration", "no speaker"} {
		var saved Chat
		var err error
		switch action {
		case "line":
			saved, err = g.SendOnly(host, chat.ID, action)
		case "narration":
			saved, err = g.Narrate(host, chat.ID, action, nil)
		case "no speaker":
			saved, err = g.GroupSend(t.Context(), host, chat.ID, action, "", Channel{}, Channel{}, nil)
		}
		if err != nil {
			t.Fatal(err)
		}
		key := sentSelection(t, g, host, saved)
		if savedLocal(t, g, host, chat.ID).get("sent") == action {
			t.Fatal("unreviewed group script ran")
		}
		out, err := g.RunSentScript(t.Context(), host, chat.ID, key.digest, key.sent)
		if err != nil || !out.Changed || savedLocal(t, g, host, chat.ID).get("sent") != action {
			t.Fatal("wrong group message", action, err)
		}
	}
	empty, err := g.GroupSend(t.Context(), host, chat.ID, "", "", Channel{}, Channel{}, nil)
	if err != nil || empty.ScriptReply != "" || empty.ScriptSent != "" {
		t.Fatal("reissued for empty group turn", err)
	}
}

func TestGroupScriptReviewLastSpeaker(t *testing.T) {
	g, host, chat := groupTurnFixture(t, "listOrder")
	defer g.Close()
	addScript(t, g, host, chat.ID, `
		eventOn("MESSAGE_RECEIVED", () => triggerSlash("/echo " + getChatMessages(-1)[0].name))
	`)
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	model := Channel{Endpoint: "https://example.invalid", Model: "fake"}
	saved, err := g.GroupSend(t.Context(), host, chat.ID, "turn", "", model, Channel{}, func(GroupProgress) {})
	if err != nil || saved.ScriptReply == "" || saved.ScriptSent != "" || len(saved.Messages) != 3 {
		t.Fatal("expected one reply offer after both speakers", err)
	}
	list, err := g.ChatScripts(host, chat.ID, "")
	if err != nil || len(list.Scripts) != 1 || !list.Scripts[0].ReplyAvailable {
		t.Fatal("missing group script", err)
	}
	run := func() (ScriptResult, error) {
		return g.RunReplyScript(t.Context(), host, chat.ID, list.Scripts[0].Digest, saved.ScriptReply)
	}
	if out, err := run(); err != nil || !slices.Equal(out.Echoes, []string{"Beta"}) {
		t.Fatal("wrong speaker", out, err)
	}
	if _, err := run(); !errors.Is(err, errScriptStale) {
		t.Fatal("replayed group offer", err)
	}
}

func TestGroupScriptBlankSpeaker(t *testing.T) {
	g, host, chat := groupTurnFixture(t, "listOrder")
	defer g.Close()
	addScript(t, g, host, chat.ID, replyHandler)
	const blank = `{"choices":[{"message":{"role":"assistant","content":"  "},"finish_reason":"stop"}]}`
	replies := []string{blank, scriptAnswer, scriptAnswer, blank}
	rememberExchange(t, func(string) (string, string) {
		body := replies[0]
		replies = replies[1:]
		return body, "application/json"
	})
	model := Channel{Endpoint: "https://example.invalid", Model: "fake"}
	for _, want := range []bool{true, false} {
		saved, err := g.GroupSend(t.Context(), host, chat.ID, "turn", "", model, Channel{}, func(GroupProgress) {})
		if err != nil || (saved.ScriptReply != "") != want || saved.ScriptSent != "" {
			t.Fatal("receipt did not follow last speaker", want, err)
		}
	}
}

func TestGroupScriptPanel(t *testing.T) {
	ctx := t.Context()
	g, host, chat := groupTurnFixture(t, "manual")
	defer g.Close()
	key := addScript(t, g, host, chat.ID, `
		let count = 0
		eventOnButton("Save", () => replaceVariables({count: ++count}))
	`)
	panel, err := g.StartScriptPanel(ctx, host, chat.ID, key.digest, "group")
	if err != nil || panel.Receipt == "" {
		t.Fatal("opening global script in group", err)
	}
	for _, want := range []string{"1", "2"} {
		panel, err = g.PressScriptPanel(ctx, "group", panel.Receipt, "Save")
		if err != nil || !panel.Result.Changed || savedLocal(t, g, host, chat.ID).get("count") != want {
			t.Fatal("group panel lost closure or branch", err)
		}
	}
	chat.Group.Members[0].Muted = true
	if _, err := g.SetGroup(host, chat.ID, *chat.Group); err != nil {
		t.Fatal(err)
	}
	if _, err := g.PressScriptPanel(ctx, "group", panel.Receipt, "Save"); !errors.Is(err, errScriptStale) || g.panel != nil {
		t.Fatal("panel survived a roster change", err)
	}
	catalog, err := g.ChatScripts(host, chat.ID, "")
	if err != nil || len(catalog.Scripts) != 1 {
		t.Fatal("missing group catalog", err)
	}
	addBound(t, g, PackTarget{Kind: "global"}, directorEveryPack(t, g, "guard", `{"director":{"secretSlots":{}}}`))
	if _, err := g.StartScriptPanel(ctx, host, chat.ID, catalog.Scripts[0].Digest, "new"); !errors.Is(err, errScriptProtected) {
		t.Fatal("ignored group protection", err)
	}
}
