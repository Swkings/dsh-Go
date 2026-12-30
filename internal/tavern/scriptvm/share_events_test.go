package scriptvm

import (
	"slices"
	"testing"
)

func TestShareEventsRegistrationAndCopies(t *testing.T) {
	inputs := sharedInputs(
		`globalThis.privateMark = true
		 $(() => eventOn("ready", word => triggerSlash("/echo " + word)))
		 eventOn("MESSAGE_SENT", async () => {
		   const packet = {rows:[{value:7}]}
		   await getContext().eventSource.emit("Packet", packet, false, null)
		   await triggerSlash("/echo " + packet.rows[0].value + "/" + getVariables().reply)
		 })`,
		`await eventEmit("READY", "registered")
		 eventOn("packet", async (packet, flag, extra) => {
		   if (globalThis.privateMark || !(packet.rows instanceof Array) || flag !== false || extra !== null) throw Error()
		   packet.rows[0].value = 8
		   await Promise.resolve()
		   await Promise.resolve()
		   await insertOrAssignVariables({reply: packet.rows[0].value})
		 })
		 eventOn("MESSAGE_SENT", () => {})`,
		`eventOn("packet", p => triggerSlash("/echo saw " + p.rows[0].value))
		 eventOn("MESSAGE_SENT", () => {})`)
	out, _, err := ShareEvents(t.Context(), inputs)
	if err != nil || len(out) != 3 || !slices.Equal(out[0].Echo, []string{"registered", "7/8"}) ||
		!slices.Equal(out[2].Echo, []string{"saw 7"}) {
		t.Fatal("registration, async completion or per-script JSON copies", err)
	}
}

func TestShareEventsOrderAndOwnership(t *testing.T) {
	const mark = `const mark = letter => () => updateVariablesWith(v => { v.trace = (v.trace || "") + letter })
	`
	inputs := sharedInputs(
		mark+`const a = mark("a"), d = mark("d")
		 eventOn("changed", a)
		 eventOn("CHANGED", a)
		 eventOn("changed", d)
		 eventOn("MESSAGE_SENT", async () => {
		   eventMakeLast("changed", d)
		   await eventEmit("changed")
		   eventClearEvent("changed")
		   await eventEmit("changed")
		   eventOn("changed", a)
		   eventClearAll()
		   await eventEmit("changed")
		 })`,
		mark+`const b = mark("b")
		 eventOn("changed", b)
		 eventOn("changed", mark("c"))
		 eventMakeFirst("changed", b)
		 eventOn("MESSAGE_SENT", () => {})`)
	_, vars, err := ShareEvents(t.Context(), inputs)
	if err != nil || vars["trace"] != "bacdbcbc" {
		t.Fatal("reordering or clearing changed a sibling's listeners", err)
	}
}

func TestShareEventsNestedOnce(t *testing.T) {
	inputs := sharedInputs(
		`eventOnce("changed", async word => {
		   if (word !== "outer" || eventEmitAndWait("inner") !== undefined) throw Error()
		   await eventEmit("changed", "nested")
		 })
		 eventOn("MESSAGE_SENT", () => {})`,
		`const seen = []
		 eventOn("inner", () => seen.push("inner"))
		 eventOn("changed", word => seen.push(word))
		 eventOn("MESSAGE_SENT", async () => {
		   await eventEmit("changed", "outer")
		   await triggerSlash("/echo " + seen.join(","))
		 })`)
	out, _, err := ShareEvents(t.Context(), inputs)
	if err != nil || len(out) != 2 || !slices.Equal(out[1].Echo, []string{"inner,nested,outer"}) {
		t.Fatal("nested dispatch did not retire the one-shot listener before reentry", err)
	}
}

func TestShareEventsNativeNamesStayLocal(t *testing.T) {
	inputs := sharedInputs(
		`eventOnce("MESSAGE_SENT", async () => {
		   eventOnce("CHAT_CHANGED", key => triggerSlash("/echo " + key))
		   for (const key of ["chat_id_changed", "js_probe", "mag_probe", ...Object.values(tavern_events)])
		     await eventEmit(key.toLowerCase(), key)
		 })`,
		`for (const key of ["JS_PROBE", "MAG_PROBE", ...Object.values(tavern_events)])
		   eventOn(key, (...args) => { if (key !== "MESSAGE_SENT" || args.length) throw Error() })`)
	out, _, err := ShareEvents(t.Context(), inputs)
	if err != nil || len(out) != 2 || !slices.Equal(out[0].Echo, []string{"chat_id_changed"}) {
		t.Fatal("a synthetic native event crossed the reviewed script boundary", err)
	}
}

func TestShareEventsRollback(t *testing.T) {
	for name, send := range map[string]string{
		"nested failure": `eventEmitAndWait("changed")`,
		"button":         `await getContext().eventSource.emit(getButtonEvent("Save"))`,
	} {
		t.Run(name, func(t *testing.T) {
			inputs := sharedInputs(
				`eventOn("MESSAGE_SENT", async () => {
				   await replaceVariables({tentative:true})
				   await triggerSlash("/setinput discard")
				   `+send+`
				 })`,
				`eventOn("changed", async () => { await Promise.resolve(); throw Error("private") })
				 eventOnButton("Save", () => triggerSlash("/echo unapproved"))
				 eventOn("MESSAGE_SENT", () => {})`)
			out, vars, err := ShareEvents(t.Context(), inputs)
			if err == nil || out != nil || vars != nil {
				t.Fatal("a failed event exposed partial output or tentative writes", err)
			}
		})
	}
}

// A later script can emit during startup. Its peers can still move or
// withdraw a native listener before the host delivers the reviewed message.
func TestShareEventsBeforeNativeSnapshot(t *testing.T) {
	inputs := sharedInputs(
		`const last = () => insertOrAssignVariables({observed:getVariables().n})
		 eventOn("MESSAGE_SENT", last)
		 eventOn("ready", () => eventMakeLast("MESSAGE_SENT", last))`,
		`eventOn("MESSAGE_SENT", () => replaceVariables({n:42}))
		 await eventEmit("ready")`)
	_, vars, err := ShareEvents(t.Context(), inputs)
	if err != nil || vars["observed"] != float64(42) {
		t.Fatal("snapshot ignored a registration change", err)
	}
	inputs[0].Content = `eventOn("MESSAGE_SENT", () => { throw Error() })
		eventOn("ready", () => eventClearAll())`
	out, vars, err := ShareEvents(t.Context(), inputs)
	if err != errNoSentListener || vars != nil || out != nil {
		t.Fatal("a removed native listener was still delivered", err)
	}
}
