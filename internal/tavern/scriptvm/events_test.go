package scriptvm

import (
	"reflect"
	"testing"
)

// The canvas can have many frames. The VM owns exactly one script and one
// reviewed action, including all listeners registered while it runs.
func TestLocalEventListeners(t *testing.T) {
	out, err := Run(t.Context(), Input{Content: `
        const seen = []
        const st = getContext(), bus = st.eventSource
        if (bus.on !== eventOn || bus.emit !== TavernHelper.eventEmit ||
            st.eventTypes !== tavern_events || st.event_types !== TavernHelper.tavern_events) throw Error()
        const a = v => seen.push("a" + v)
        const b = v => seen.push("b" + v)
        const first = bus.once("changed", a)
        TavernHelper.eventOn("CHANGED", a)
        bus.on("changed", b)
        eventOnce("changed", b)
        bus.makeLast("changed", a)
        await bus.emit("changed", 1)
        await eventEmit("changed", 2)
        const replacement = eventMakeFirst("changed", a)
        first.stop()
        await eventEmit("changed", 3)
        replacement.stop()
        await eventEmit("changed", 4)
        bus.off("changed", b)
        await eventEmit("changed", 5)
        eventOn("one", a)
        eventOn("two", a)
        eventOn("one", b)
        eventClearListener(a)
        await eventEmit("two", 6)
        await eventEmit("one", 7)
        eventClearEvent("ONE")
        await eventEmit("one", 8)
        eventOn("chat_id_changed", a)
        await eventEmit(tavern_events.CHAT_CHANGED, 9)
        eventOn("__proto__", b)
        await eventEmit("__proto__", 10)
        eventClearAll()
        await eventEmit("chat_changed", 11)
        await eventEmit("__proto__", 12)
        await triggerSlash("/echo " + seen.join(","))
    `})
	if err != nil || !reflect.DeepEqual(out.Echo, []string{"b1,a1,b2,a3,b3,b4,b7,a9,b10"}) {
		t.Fatal("listener order or lifetime", out.Echo, err)
	}
}

func TestLocalEventSnapshotAndReentry(t *testing.T) {
	out, err := Run(t.Context(), Input{Content: `
        const seen = []
        function later(n){ seen.push("later" + n) }
        eventOnce("x", async (n, payload) => {
            seen.push(payload.text)
            eventRemoveListener("x", later)
            eventOn("x", j => seen.push("new" + j))
            await eventEmit("X", n + 1)
            seen.push("done")
        })
        eventOn("x", later)
        const pending = eventEmit("x", 1, {text:"once"})
        if (eventEmitAndWait("x", 3) !== undefined) throw Error()
        seen.push("sync")
        if (await pending !== undefined) throw Error()
        await triggerSlash("/echo " + seen.join(","))
    `})
	if err != nil || !reflect.DeepEqual(out.Echo, []string{"once,new2,later1,new3,sync,done"}) {
		t.Fatal("dispatch snapshot, nested once or timing", out.Echo, err)
	}
}

func TestLocalEventIsolatedButton(t *testing.T) {
	in := Input{ID: "script", Button: "Go", Content: `
        eventOnButton("go", () => { throw Error("wrong button") })
        eventOn(tavern_events.MESSAGE_RECEIVED, () => { throw Error("unexpected engine event") })
        eventOnce(getButtonEvent("Go"), async () => {
            await Promise.resolve()
            eventEmitAndWait("first")
        })
        eventOn("first", async () => {
            await Promise.resolve()
            eventEmit("second", 7)
        })
        eventOn("second", async n => {
            await Promise.resolve()
            await replaceVariables({n})
            await triggerSlash("/setinput " + n)
        })
    `}
	got, err := Run(t.Context(), in)
	if err != nil || got.Input == nil || *got.Input != "7" || got.Variables["n"] != float64(7) {
		t.Fatal("detached nested write", err)
	}
	out, err := Run(t.Context(), Input{ID: in.ID, Content: `await eventEmit("second"); await eventEmit(tavern_events.MESSAGE_RECEIVED)`})
	if err != nil || out.Input != nil || out.Variables != nil {
		t.Fatal("listener crossed runs", err)
	}
}

func TestLocalEventRollback(t *testing.T) {
	for name, code := range map[string]string{
		"nested":       `eventOn("fail", async () => {await Promise.resolve(); throw Error("private")});eventOn("outer", () => {eventEmitAndWait("fail")});eventEmit("outer")`,
		"caught":       `eventOn("fail", () => {throw Error("private")});try {await eventEmit("fail")} catch {}`,
		"pending":      `eventOn("wait", () => new Promise(()=>{}));eventEmitAndWait("wait")`,
		"scope":        `eventOnce("write", () => replaceVariables({}, {type:"global"}));await eventEmit("write")`,
		"button":       `eventOnButton("other",()=>{});await eventEmit(getButtonEvent("other"))`,
		"button alias": `eventOnButton("other",()=>{});getContext().eventSource.emit(getButtonEvent("other"))`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Run(t.Context(), Input{Content: `await replaceVariables({x:1});await triggerSlash("/echo private");` + code})
			if err != errFailed || !reflect.DeepEqual(got, Result{}) {
				t.Fatal("failure escaped VM", err)
			}
		})
	}
}
