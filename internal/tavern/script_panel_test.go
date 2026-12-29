package tavern

import (
	"bytes"
	"errors"
	"os"
	"slices"
	"testing"
	"time"
)

func TestScriptPanelActions(t *testing.T) {
	l, card, id := directorLibrary(t, rememberCard, "")
	k := addScript(t, l, card, id, `
		let n = 0
		await replaceVariables({n: ++n})
		await triggerSlash("/echo start")
		eventOnButton("Hidden", () => { throw Error() })
		eventOnButton("Other", () => { throw Error() })
		eventOn("MESSAGE_SENT", () => { throw Error() })
		$(async () => {
			await Promise.resolve()
			eventOnButton("Save", async () => {
				if (getVariables().n !== n) throw Error()
				await insertOrAssignVariables({n: ++n})
				await triggerSlash("/setinput choice" + n)
			})
		})
	`)
	ctx := t.Context()
	first, err := l.StartScriptPanel(ctx, card, id, k.digest, "page")
	if err != nil || first.PanelID != "page" || first.Receipt == "" || !first.Result.Changed ||
		!slices.Equal(first.Result.Echoes, []string{"start"}) || !slices.Equal(first.Buttons, []ScriptButton{{"Save", true}}) {
		t.Fatal("panel did not bind a single authorized control", err)
	}
	press := func(panel, receipt, button string) ScriptPanel {
		t.Helper()
		out, err := l.PressScriptPanel(ctx, panel, receipt, button)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, bad := range [][3]string{{"page", "", "Save"}, {"old", first.Receipt, "Save"}, {"page", first.Receipt, "Hidden"}, {"page", first.Receipt, "Other"}} {
		if _, err := l.PressScriptPanel(ctx, bad[0], bad[1], bad[2]); !errors.Is(err, errScriptStale) {
			t.Fatal("unchecked button or receipt", err)
		}
	}
	next := press("page", first.Receipt, "Save")
	if next.Receipt == "" || next.Receipt == first.Receipt || next.Result.Input == nil || *next.Result.Input != "choice2" ||
		!next.Result.Changed || len(next.Result.Echoes) != 0 || savedLocal(t, l, card, id).get("n") != "2" {
		t.Fatal("failed to preserve the closure after startup's variable commit")
	}
	if _, err := l.PressScriptPanel(ctx, "page", first.Receipt, "Save"); !errors.Is(err, errScriptStale) {
		t.Fatal("replayed an earlier button press", err)
	}
	last := press("page", next.Receipt, "Save")
	if last.Result.Input == nil || *last.Result.Input != "choice3" || savedLocal(t, l, card, id).get("n") != "3" {
		t.Fatal("button reset state")
	}
	if err := l.CloseScriptPanel("page"); err != nil || l.panel != nil {
		t.Fatal("close depended on a rotating receipt", err)
	}
	if _, err := l.PressScriptPanel(ctx, "page", last.Receipt, "Save"); !errors.Is(err, errScriptStale) {
		t.Fatal("pressed a closed panel", err)
	}
	path, _ := l.path(card, id)
	branch, err := os.ReadFile(path + ".tree")
	if err != nil {
		t.Fatal(err)
	}
	history, err := l.Export(card, id)
	if err != nil || bytes.Contains(history, []byte(last.Receipt)) || bytes.Contains(branch, []byte(last.Receipt)) {
		t.Fatal("persisted a panel credential", err)
	}
}

func TestScriptPanelOneShotAndRetirement(t *testing.T) {
	l, card, id := directorLibrary(t, rememberCard, "")
	k := addScript(t, l, card, id, `
		let n=0
		eventOnce(getButtonEvent("Save"), () => triggerSlash("/echo " + ++n))
	`)
	ctx := t.Context()
	first, err := l.StartScriptPanel(ctx, card, id, k.digest, "a")
	if err != nil || first.Receipt == "" {
		t.Fatal("open", err)
	}
	next, err := l.StartScriptPanel(ctx, card, id, k.digest, "b")
	if err != nil || next.Receipt == "" {
		t.Fatal("replacement", err)
	}
	if err := l.CloseScriptPanel("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.PressScriptPanel(ctx, "a", first.Receipt, "Save"); !errors.Is(err, errScriptStale) {
		t.Fatal("old panel acted on its replacement", err)
	}
	if v, err := l.RunScript(ctx, card, id, k.digest, "Save"); err != nil || !slices.Equal(v.Echoes, []string{"1"}) {
		t.Fatal("one-shot lost its independent instance", err)
	}
	v, err := l.PressScriptPanel(ctx, "b", next.Receipt, "Save")
	if err != nil || !slices.Equal(v.Result.Echoes, []string{"1"}) || v.Buttons == nil || len(v.Buttons) != 0 || v.Receipt != "" || l.panel != nil {
		t.Fatal("retired once listener kept an idle panel", err)
	}
}

func TestScriptPanelGuards(t *testing.T) {
	ctx := t.Context()
	l, card, id := directorLibrary(t, rememberCard, "")
	k := addScript(t, l, card, id, `await triggerSlash("/echo done"); eventOnButton("Hidden", () => {})`)
	v, err := l.StartScriptPanel(ctx, card, id, k.digest, "hidden")
	if err != nil || !slices.Equal(v.Result.Echoes, []string{"done"}) || v.Buttons == nil || len(v.Buttons) != 0 || v.Receipt != "" || l.panel != nil {
		t.Fatal("no active visible listener", err)
	}
	g, host, group := groupTurnFixture(t, "manual")
	defer g.Close()
	gk := addScript(t, g, host, group.ID, `throw Error()`)
	if _, err := g.StartScriptPanel(ctx, host, group.ID, gk.digest, "group"); !errors.Is(err, errScriptPanelGroup) {
		t.Fatal("group script ran", err)
	}
	addBound(t, l, PackTarget{Kind: "global"}, directorEveryPack(t, l, "guard", `{"director":{"secretSlots":{}}}`))
	if _, err := l.StartScriptPanel(ctx, card, id, k.digest, "protected"); !errors.Is(err, errScriptProtected) {
		t.Fatal("ignored active binding", err)
	}
}

func TestScriptPanelInvalidation(t *testing.T) {
	for _, op := range []string{"hidden", "switch", "disable", "protect", "turn", "failure"} {
		t.Run(op, func(t *testing.T) {
			l, card, id := directorLibrary(t, `{"name":"Guide","first_mes":"first"}`, "")
			k := addScript(t, l, card, id, `eventOnButton("Save", async () => {
				await triggerSlash("/echo discard")
				await replaceVariables({bad: true})
				throw Error()
			})`)
			ctx := t.Context()
			v, err := l.StartScriptPanel(ctx, card, id, k.digest, "page")
			if err != nil {
				t.Fatal(err)
			}
			want := "tavern/script-stale"
			switch op {
			case "hidden":
				_, err = l.SetHidden(card, id, 1, true)
			case "switch":
				_, err = l.New(card, "", "")
			case "disable":
				_, err = l.SetGlobalScriptEnabled("test", false)
			case "protect":
				addBound(t, l, PackTarget{Kind: "global"}, directorEveryPack(t, l, "guard", `{"director":{"secretSlots":{}}}`))
				want = "tavern/script-protected"
			case "turn":
				_, err = l.SendOnly(card, id, "manual")
			case "failure":
				want = "tavern/script-failed"
			}
			if err != nil {
				t.Fatal(err)
			}
			out, err := l.PressScriptPanel(ctx, "page", v.Receipt, "Save")
			if err == nil || err.Error() != want || l.panel != nil || len(out.Result.Echoes) != 0 || savedLocal(t, l, card, id)["bad"] != nil {
				t.Fatal("stale or failed panel published a result", err)
			}
		})
	}
}

func TestScriptPanelCloseDuringAction(t *testing.T) {
	for _, start := range []bool{true, false} {
		l, card, id := directorLibrary(t, rememberCard, "")
		body := `await replaceVariables({bad:true}); for (;;) {}`
		if !start {
			body = `eventOnButton("Save", async () => { ` + body + ` })`
		}
		k := addScript(t, l, card, id, body)
		ctx := t.Context()
		var v ScriptPanel
		if !start {
			var err error
			v, err = l.StartScriptPanel(ctx, card, id, k.digest, "page")
			if err != nil {
				t.Fatal(err)
			}
		}
		done := make(chan error, 1)
		go func() {
			if start {
				_, err := l.StartScriptPanel(ctx, card, id, k.digest, "page")
				done <- err
			} else {
				_, err := l.PressScriptPanel(ctx, "page", v.Receipt, "Save")
				done <- err
			}
		}()
		for {
			l.mu.Lock()
			busy := l.panel != nil && l.panel.cancel != nil
			l.mu.Unlock()
			if busy {
				break
			}
			select {
			case err := <-done:
				t.Fatal("action ended before close", err)
			case <-time.After(time.Millisecond):
			}
		}
		if !start {
			if _, err := l.PressScriptPanel(ctx, "page", v.Receipt, "Save"); !errors.Is(err, errShelfBusy) {
				t.Fatal("concurrent press accepted", err)
			}
		}
		if err := l.CloseScriptPanel("page"); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, errScriptStale) || savedLocal(t, l, card, id)["bad"] != nil {
			t.Fatal("late result survived close", err)
		}
	}
}

func TestScriptPanelRecheckBeforePublish(t *testing.T) {
	l, card, id := directorLibrary(t, rememberCard, "")
	key := addScript(t, l, card, id, `
		eventOnButton("Save", async () => {
			await replaceVariables({bad:true})
			await triggerSlash("/setinput discard")
		})
	`)
	ctx := t.Context()
	v, err := l.StartScriptPanel(ctx, card, id, key.digest, "page")
	if err != nil {
		t.Fatal(err)
	}
	defer l.CloseScriptPanel("page")
	p, in, _, err := l.beginScriptPanel("page", v.Receipt, scriptSelection{button: "Save"}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.vm.Press(ctx, "Save")
	if err != nil || out.Variables["bad"] != true || out.Input == nil {
		t.Fatal("missing proposed write", err)
	}
	// The binding changes after the VM has finished but before publication.
	addBound(t, l, PackTarget{Kind: "global"}, directorEveryPack(t, l, "guard", `{"director":{"secretSlots":{}}}`))
	l.mu.Lock()
	p.cancel = nil
	result, err := l.finishScriptPanel(p, in.Variables, out)
	l.mu.Unlock()
	if !errors.Is(err, errScriptProtected) || result.Result.Input != nil || savedLocal(t, l, card, id)["bad"] != nil {
		t.Fatal("published after a secret binding was activated", err)
	}
}

func TestScriptPanelStartupFailure(t *testing.T) {
	l, card, id := directorLibrary(t, rememberCard, "")
	key := addScript(t, l, card, id, `
		eventOnButton("Save", () => {})
		await replaceVariables({bad:true})
		throw Error()
	`)
	v, err := l.StartScriptPanel(t.Context(), card, id, key.digest, "page")
	if err == nil || err.Error() != "tavern/script-failed" || l.panel != nil || v.Receipt != "" || savedLocal(t, l, card, id)["bad"] != nil {
		t.Fatal("failed startup exposed controls or wrote the chat", err)
	}
}
