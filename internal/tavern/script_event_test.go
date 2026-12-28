package tavern

import (
	"errors"
	"testing"
)

func TestScriptLocalEventTransaction(t *testing.T) {
	l, card, chat := directorLibrary(t, `{"name":"Guide","first_mes":"ready"}`, "")
	key := addScript(t, l, card, chat, `
        eventOnButton("Hidden", () => replaceVariables({hidden:true}))
        eventOnButton("Save", async () => {
            eventEmitAndWait("increment")
            await eventEmit("increment")
        })
        eventOnce("increment", async () => {
            await Promise.resolve()
            await updateVariablesWith(v => {v.n=(v.n||0)+1})
            await triggerSlash("/setinput " + getVariables().n)
        })
    `)
	if _, err := l.RunScript(t.Context(), card, chat, key.digest, "Hidden"); !errors.Is(err, errScriptStale) {
		t.Fatal("hidden button accepted", err)
	}
	if got, err := l.RunScript(t.Context(), card, chat, key.digest, ""); err != nil || got.Changed || got.Input != nil {
		t.Fatal("registration triggered an action", err)
	}
	got, err := l.RunScript(t.Context(), card, chat, key.digest, "Save")
	if err != nil || !got.Changed || got.Input == nil || *got.Input != "1" || savedLocal(t, l, card, chat).get("n") != "1" {
		t.Fatal("pending event did not commit exactly once", err)
	}
	if _, err := l.RunScript(t.Context(), card, chat, key.digest, "Save"); !errors.Is(err, errScriptStale) {
		t.Fatal("accepted stale snapshot", err)
	}
}

func TestScriptLocalEventFailure(t *testing.T) {
	for name, code := range map[string]string{
		"spoof":     `await eventEmit(getButtonEvent("Hidden"))`,
		"unawaited": `eventEmitAndWait("changed")`,
	} {
		t.Run(name, func(t *testing.T) {
			l, card, chat := directorLibrary(t, `{"name":"Guide"}`, `{"chat_metadata":{"variables":{"n":1}}}`)
			key := addScript(t, l, card, chat, `
                eventOnButton("Hidden", () => replaceVariables({hidden:true}))
                eventOn("changed", async () => {await Promise.resolve();throw Error("private")})
                eventOnButton("Save", async () => {
                    await replaceVariables({n:2})
                    await triggerSlash("/echo private")
                    await triggerSlash("/setinput private")
                    `+code+`
                })
            `)
			got, err := l.RunScript(t.Context(), card, chat, key.digest, "Save")
			if err == nil || err.Error() != "tavern/script-failed" || got.Changed || got.Input != nil || len(got.Echoes) != 0 ||
				savedLocal(t, l, card, chat).get("n") != "1" {
				t.Fatal("failed action changed branch", err)
			}
		})
	}
}
