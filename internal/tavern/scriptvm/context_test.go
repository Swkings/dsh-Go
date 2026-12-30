package scriptvm

import (
	"slices"
	"testing"
)

func TestContextLocalVariableCopies(t *testing.T) {
	got, err := Run(t.Context(), Input{
		Variables: map[string]any{"roster": []string{"Zoe", "Ada"}, "none": nil, "text": "[1]", "__proto__": 7},
		Content: `
			const ctx = TavernHelper.getContext(), local = ctx.variables.local
			if (ctx !== SillyTavern.getContext() || ctx.variables.global || local.set ||
			    local.get("none") !== null || local.get("missing") !== undefined ||
			    local.get("text") !== "[1]" || local.get("__proto__") !== 7 || local.get("toString") !== undefined) throw Error()
			local.get("roster").sort()
			ctx.chatMetadata.variables.roster.length = 0
			if (getVariables().roster[0] !== "Zoe" || getContext().chatMetadata.variables.roster[0] !== "Zoe") throw Error()
			for (const type of ["global","character","message","script"]) {
				let rejected = false
				try { getVariables({type}) } catch { rejected = true }
				if (!rejected) throw Error()
			}
			await triggerSlash("/echo " + local.get("roster").join(","))
		`,
	})
	if err != nil || got.Variables != nil || !slices.Equal(got.Echo, []string{"Zoe,Ada"}) {
		t.Fatal("read escaped chat scope or mutated variables", err)
	}
}

func TestContextLocalVariableContinuation(t *testing.T) {
	in := Input{MessageSent: true, Variables: map[string]any{"n": 1}, Content: `
		const ctx = getContext(), local = ctx.variables.local
		eventOn("MESSAGE_SENT", async () => {
			const n = local.get("n")
			const previous = ctx.chatMetadata
			await replaceVariables({n:n+1})
			if (previous.variables.n !== n || ctx.chatMetadata.variables.n !== n+1) throw Error()
			await triggerSlash("/echo " + local.get("n"))
		})
	`}
	l, first, err := StartListener(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	in.Variables = map[string]any{"n": 8}
	next, err := l.Dispatch(t.Context(), in)
	if err != nil || !slices.Equal(first.Echo, []string{"2"}) || !slices.Equal(next.Echo, []string{"9"}) ||
		next.Variables["n"] != float64(9) {
		t.Fatal("retained getters did not follow writes and the new snapshot", err)
	}
}
