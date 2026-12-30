package tavern

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func groupListener(t *testing.T, source string) (*Library, string, string, Channel) {
	t.Helper()
	g, host, chat := groupTurnFixture(t, "listOrder")
	t.Cleanup(func() { g.Close() })
	preset, err := g.ImportPreset("Group", []byte(`{"main_prompt":"PHASE {{getvar::phase}}"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = g.SetPrompts(host, chat.ID, PromptChoice{PresetID: preset.ID}); err != nil {
		t.Fatal(err)
	}
	addScript(t, g, host, chat.ID, source)
	line, err := g.SendOnly(host, chat.ID, "start")
	if err != nil {
		t.Fatal(err)
	}
	if !listen(t, g, sentSelection(t, g, host, line), false).Retained {
		t.Fatal("listener not retained")
	}
	return g, host, chat.ID, Channel{Endpoint: "https://example.invalid", Model: "fake"}
}

const groupEvents = `
	let step = 0
	async function note() {
		const last = getChatMessages(-1)[0]
		const phase = last.name + ++step
		await insertOrAssignVariables({phase})
		await triggerSlash("/echo " + phase)
	}
	eventOn("MESSAGE_SENT", note)
	eventOn("MESSAGE_RECEIVED", note)
`

func TestGroupListenerBeforeNextActor(t *testing.T) {
	g, host, id, channel := groupListener(t, groupEvents)
	var prompts []string
	rememberExchange(t, func(body string) (string, string) {
		prompts = append(prompts, body)
		return scriptAnswer, "application/json"
	})
	for i, text := range []string{"second", ""} {
		result, err := g.GroupSendWithListener(t.Context(), host, id, text, "", listenerPage, channel, Channel{}, func(GroupProgress) {})
		if err != nil || result.Chat == nil || result.Chat.ScriptReply != "" || result.Chat.ScriptSent != "" || len(result.Results) != 1 || !result.Results[0].Retained {
			t.Fatal("missing group delivery", i, err, result.Results)
		}
		want := []string{"Beta4", "Beta6"}[i]
		if savedLocal(t, g, host, id).get("phase") != want || !slices.Equal(result.Results[0].Result.Echoes, []string{want}) {
			t.Fatal("last dispatch did not persist", i, result.Results)
		}
	}
	if len(prompts) != 4 {
		t.Fatal("extra model request", len(prompts))
	}
	for i, want := range []string{"User2", "Alpha3", "Beta4", "Alpha5"} {
		if !strings.Contains(prompts[i], "PHASE "+want) {
			t.Errorf("request %d missed the previous event variable %q", i, want)
		}
	}
}

func TestGroupListenerRequiresCurrentPermission(t *testing.T) {
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	for _, action := range []string{"manual", "wrong", "close", "revoke", "disable", "cancel", "revoke-last", "disable-last", "cancel-last"} {
		t.Run(action, func(t *testing.T) {
			op, last := strings.CutSuffix(action, "-last")
			g, host, id, model := groupListener(t, groupEvents)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			page := listenerPage
			want := "User1"
			switch op {
			case "wrong":
				page = "different"
			case "close":
				g.CloseScriptListener(page)
			case "manual":
				chat, err := g.GroupSend(ctx, host, id, "turn", "", model, Channel{}, func(GroupProgress) {})
				if err != nil || chat.ScriptReply == "" || chat.ScriptContinuation == "" || savedLocal(t, g, host, id).get("phase") != want {
					t.Fatal("manual review dispatched automatically or lost offer", err)
				}
				return
			case "revoke", "cancel", "disable":
				want = "Alpha3"
			}
			actor, completed := "Alpha", 1
			if last {
				actor, completed, want = "Beta", 2, "Beta4"
			}
			result, err := g.GroupSendWithListener(ctx, host, id, "turn", "", page, model, Channel{}, func(p GroupProgress) {
				if p.Completed != completed || p.Name != actor || p.Delta != "" {
					return
				}
				switch op {
				case "revoke":
					g.CloseScriptListener(page)
				case "cancel":
					cancel()
				case "disable":
					if _, err := g.SetGlobalScriptEnabled("test", false); err != nil {
						t.Fatal(err)
					}
				}
			})
			if op == "cancel" {
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			} else if err != nil || len(result.Results) != 0 || result.Chat == nil || len(result.Chat.Messages) != 4 {
				t.Fatal("lost committed chat or unauthorized preview", err, result.Results)
			}
			if g.listener != nil || savedLocal(t, g, host, id).get("phase") != want {
				t.Fatal("callback survived revocation")
			}
		})
	}
}

func TestGroupListenerCloseDuringDispatch(t *testing.T) {
	g, host, id, channel := groupListener(t, `
		eventOnce("MESSAGE_SENT", () => replaceVariables({phase:"init"}))
		eventOn("MESSAGE_RECEIVED", async () => {
			await replaceVariables({phase:"discard"})
			for (;;) {}
		})
	`)
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	done := make(chan error, 1)
	var result ScriptListenersResult
	ctx := t.Context()
	go func() {
		var err error
		result, err = g.GroupSendWithListener(ctx, host, id, "", "", listenerPage, channel, Channel{}, func(GroupProgress) {})
		done <- err
	}()
	for {
		g.mu.Lock()
		running := g.listener != nil && g.listener.cancel != nil
		g.mu.Unlock()
		if running {
			break
		}
		select {
		case err := <-done:
			t.Fatal("dispatch did not stay active", err)
		case <-time.After(time.Millisecond):
		}
	}
	g.CloseScriptListener(listenerPage)
	if err := <-done; err != nil || result.Chat == nil || len(result.Chat.Messages) != 3 ||
		len(result.Results) != 0 || savedLocal(t, g, host, id).get("phase") != "init" || g.listener != nil {
		t.Fatal("revocation interrupted speakers or leaked a script write", err)
	}
}

func TestGroupListenerRetiresIndividualScripts(t *testing.T) {
	g, host, chat := groupTurnFixture(t, "listOrder")
	defer g.Close()
	sources := []string{
		`eventOn("MESSAGE_SENT", () => triggerSlash("/echo " + getChatMessages(-1)[0].message))`,
		`eventOnce("MESSAGE_SENT", () => {})
		eventOnce("MESSAGE_RECEIVED", () => triggerSlash("/setinput " + getChatMessages(-1)[0].name))`,
		`eventOnce("MESSAGE_SENT", () => {})
		eventOn("MESSAGE_RECEIVED", async () => {await replaceVariables({bad:true}); throw Error("private")})`,
		groupEvents,
	}
	var rows []scriptRow
	for i, source := range sources {
		rows = append(rows, scriptRow{"id": string(rune('a' + i)), "type": "script", "enabled": true, "content": source})
	}
	if _, err := g.ImportGlobalScripts(encoded(rows)); err != nil {
		t.Fatal(err)
	}
	first, err := g.SendOnly(host, chat.ID, "start")
	if err != nil {
		t.Fatal(err)
	}
	d := listenerDigests(t, g, host, chat.ID)
	if _, err = g.ListenScripts(t.Context(), host, chat.ID, d, listenerPage, "", first.ScriptSent, false); err != nil {
		t.Fatal(err)
	}
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	send := func(text string) []ScriptListenerItem {
		result, err := g.GroupSendWithListener(t.Context(), host, chat.ID, text, "", listenerPage, Channel{Endpoint: "https://example.invalid", Model: "fake"}, Channel{}, func(GroupProgress) {})
		if err != nil {
			t.Fatal(err)
		}
		return result.Results
	}
	items := send("next")
	if len(items) != 4 || !items[0].Retained || !slices.Equal(items[0].Result.Echoes, []string{"next"}) ||
		items[1].Retained || items[1].Result.Input == nil || *items[1].Result.Input != "Alpha" ||
		items[2].Retained || items[2].Error != "tavern/script-failed" || !items[3].Retained ||
		!slices.Equal(items[3].Result.Echoes, []string{"Beta4"}) || savedLocal(t, g, host, chat.ID)["bad"] != nil {
		t.Fatal("lost per-script output or ownership", items)
	}
	next := send("")
	if len(next) != 2 || !next[0].Skipped || !next[0].Retained || !slices.Equal(next[1].Result.Echoes, []string{"Beta6"}) {
		t.Fatal("a retired member continued or affected its neighbor", next)
	}
}

func TestGroupListenerFailureKeepsActor(t *testing.T) {
	g, host, id, channel := groupListener(t, `
		eventOnce("MESSAGE_SENT", () => replaceVariables({phase:"init"}))
		eventOn("MESSAGE_RECEIVED", async () => {
			await replaceVariables({phase:"bad"})
			await triggerSlash("/setinput discard")
			throw Error("private")
		})
	`)
	rememberExchange(t, func(string) (string, string) { return scriptAnswer, "application/json" })
	result, err := g.GroupSendWithListener(t.Context(), host, id, "turn", "", listenerPage, channel, Channel{}, func(GroupProgress) {})
	if err != nil || result.Chat == nil || len(result.Chat.Messages) != 4 || len(result.Results) != 1 ||
		result.Results[0].Error != "tavern/script-failed" || result.Results[0].Result.Input != nil || result.Results[0].Retained ||
		g.listener != nil || savedLocal(t, g, host, id).get("phase") != "init" {
		t.Fatal("script failure escaped or lost a group reply", err, result.Results)
	}
}
