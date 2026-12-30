package scriptvm

import (
	"context"
	"reflect"
	"slices"
	"testing"
)

func sharedInputs(sources ...string) []Input {
	var inputs []Input
	for _, source := range sources {
		inputs = append(inputs, Input{Content: source, MessageSent: true, Variables: map[string]any{"n": 0}})
	}
	return inputs
}

func TestCooperateOrder(t *testing.T) {
	inputs := sharedInputs(
		`globalThis.privateState = 1
		 eventOn("MESSAGE_SENT",async()=>{
		   const v=getVariables()
		   await Promise.resolve()
		   await insertOrAssignVariables({late:"A",seen:v.n})
		   await triggerSlash("/echo "+getVariables().n)
		 })
		 eventMakeFirst("MESSAGE_SENT",()=>insertOrAssignVariables({n:getVariables().n+1}))`,
		`if(globalThis.privateState)throw Error()
		 const first=()=>replaceVariables({n:4})
		 eventOn("message_sent",first)
		 eventMakeFirst("message_sent",first)
		 eventOn("message_sent",async()=>{
		  if (getContext().variables.local.get("late")!==undefined) throw Error()
		  await insertOrAssignVariables({n:getVariables().n+1})
		  await triggerSlash("/setinput "+getContext().chatMetadata.variables.late)
		 })`)
	results, variables, err := Cooperate(t.Context(), inputs)
	if err != nil || len(results) != 2 || !reflect.DeepEqual(variables, map[string]any{"n": float64(6), "seen": float64(5), "late": "A"}) ||
		!slices.Equal(results[0].Echo, []string{"6"}) || results[1].Input == nil || *results[1].Input != "A" {
		t.Fatalf("wrong callback order or stale variables: %+v %v %v", results, variables, err)
	}
}

func TestCooperateAbort(t *testing.T) {
	for name, source := range map[string]string{
		"sibling exception": `eventOn("MESSAGE_SENT",async()=>{await Promise.resolve();throw Error("private")})`,
		"missing":           `eventOn("MESSAGE_RECEIVED",()=>{})`,
		"no progress":       `eventOn("MESSAGE_SENT",()=>new Promise(()=>{}))`,
		"nested":            `eventOn("MESSAGE_SENT",()=>{eventEmitAndWait("bad")});eventOnce("bad",()=>{throw Error("private")})`,
	} {
		t.Run(name, func(t *testing.T) {
			results, variables, err := Cooperate(t.Context(), sharedInputs(
				`eventOn("MESSAGE_SENT",()=>{replaceVariables({n:3});triggerSlash("/echo secret")})`, source))
			if results != nil || variables != nil || err == nil || (name == "missing" && err != errNoSentListener) {
				t.Fatal("partial result escaped", err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := Cooperate(ctx, sharedInputs("", "")); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestCooperateReply(t *testing.T) {
	inputs := sharedInputs(
		`const record = letter => updateVariablesWith(v => { v.trace = (v.trace || "") + letter })
  const last = () => record("b")
  eventMakeFirst("MESSAGE_RECEIVED", last)
  eventOn("MESSAGE_RECEIVED", () => record("a"))
  eventMakeLast("MESSAGE_RECEIVED", last)
  eventOn("internal", () => {throw Error()})`,
		`eventOn("MESSAGE_RECEIVED", async () => {
    eventEmit("internal")
    await triggerSlash("/echo " + getVariables().trace)
  })`,
		`$(() => eventMakeFirst("MESSAGE_RECEIVED", () => replaceVariables({trace:"c"})))`,
		`eventOnce("MESSAGE_RECEIVED", () => insertOrAssignVariables({last:true}))`)
	for i := range inputs {
		inputs[i].MessageSent = false
		inputs[i].MessageReceived = true
	}
	got, variables, err := Cooperate(t.Context(), inputs)
	if err != nil || len(got) != 4 || !slices.Equal(got[1].Echo, []string{"cab"}) || variables["last"] != true || variables["trace"] != "cab" {
		t.Fatal("callback reordering, ready hooks or event isolation", err)
	}
	inputs[3].Content = "eventOn('MESSAGE_SENT',()=>{})"
	if _, _, err = Cooperate(t.Context(), inputs); err != errNoListener {
		t.Fatal("wrong event accepted", err)
	}
}

func TestCooperateTimeout(t *testing.T) {
	results, variables, err := Cooperate(t.Context(), sharedInputs(
		`eventOn("MESSAGE_SENT",()=>replaceVariables({n:2}))`,
		`eventOn("MESSAGE_SENT",async()=>{await Promise.resolve(); for(;;){} })`))
	if results != nil || variables != nil || err != errTimeout {
		t.Fatal("group escaped time budget", err)
	}
}

func TestCooperateStaleUpdater(t *testing.T) {
	const update = `eventOn("MESSAGE_SENT", () => updateVariablesWith(async v => {
			await Promise.resolve()
			v.fromFirst = 1
		}))`
	results, variables, err := Cooperate(t.Context(), sharedInputs(update,
		`eventOn("MESSAGE_SENT", () => insertOrAssignVariables({fromSecond:2}))`))
	if results != nil || variables != nil || err != errFailed {
		t.Fatal("stale async replacement overwrote a peer", err)
	}
	results, variables, err = Cooperate(t.Context(), sharedInputs(update,
		`eventOn("MESSAGE_SENT", () => insertVariables({n:100}))`))
	if err != nil || variables["fromFirst"] != float64(1) || variables["n"] != float64(0) || results[1].Variables != nil {
		t.Fatal("non-overwriting insert invalidated an unchanged snapshot", err)
	}
}
