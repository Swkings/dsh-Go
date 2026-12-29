package scriptvm

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Exercise the raw output boundary independent of the public two-second deadline.
func execute(ctx context.Context, source string) (Result, error) {
	var p Panel
	defer p.Close()
	return p.call(ctx, source, "", false)
}

func TestButton(t *testing.T) {
	in := Input{
		ID: "one", Name: "操作", Button: "继续",
		Messages:  []Message{{"我", "user", "问题"}, {"她", "assistant", "回答"}, {"我", "user", "追问"}},
		Variables: map[string]any{"n": float64(1)},
		Content: `
		$(async () => {
		  const helper = window.TavernHelper
		  eventOnButton("其他", () => { throw "wrong button" })
		  eventOnButton("继续", () => { throw "stopped" }).stop()
		  const fn = async () => {
		    const rows = getChatMessages("0-{{lastMessageId}}", {role:"user"})
		    if(rows.length !== 2 || rows[1].message_id !== 2 || getLastMessageId() !== 2) throw "floor"
		    if(getChatMessages("-2--1")[0].message !== "回答" || getChatMessages(-1, {hide_state:"hidden"}).length) throw "range"
		    rows[0].message = "mutated"
		    if(getChatMessages(0)[0].message !== "问题") throw "snapshot"
		    const old = getVariables()
		    old.n = 0
		    await updateVariablesWith(async v => { v.n++ }, {type:"chat"})
		    const pending = replaceVariables({n:getVariables().n+1, label:getScriptName()})
		    if(getVariables().n !== 3) throw "write through"
		    const saved = await pending
		    saved.n = 42
		    await helper.triggerSlash("/echo " + getScriptId() + getContext().chat[1].mes)
		    await triggerSlash("/setinput " + getChatMessages(-1)[0].message)
		  }
		  helper.eventOn(helper.getButtonEvent("继续"), fn)
		  eventOnButton("继续", fn)
		})`,
	}
	out, err := Run(t.Context(), in)
	if err != nil || !reflect.DeepEqual(out.Variables, map[string]any{"n": float64(3), "label": "操作"}) ||
		!reflect.DeepEqual(out.Echo, []string{"one回答"}) || out.Input == nil || *out.Input != "追问" || in.Variables["n"] != float64(1) {
		t.Fatal(out, err)
	}
}

func TestRunIsolation(t *testing.T) {
	const text = "中文\n'); throw 'injected'; //"
	in := Input{Messages: []Message{{"name", "user", text}}, Content: `
	  if(globalThis.already || typeof std !== "undefined" || typeof os !== "undefined" ||
	     typeof fetch !== "undefined" || typeof XMLHttpRequest !== "undefined" ||
	     typeof process !== "undefined" || typeof require !== "undefined" ||
	     typeof document !== "undefined" || typeof WebAssembly !== "undefined" ||
	     typeof wails !== "undefined" || typeof Wails !== "undefined") throw "unexpected globals"
	  globalThis.already = true
	  for(const spec of ["qjs:std","os","file:///etc/hosts","https://example.invalid/module.js"]){
	    let denied = false
	    try { await import(spec) } catch { denied = true }
	    if(!denied) throw "module imported"
	  }
	  await triggerSlash("/echo " + getChatMessages(0)[0].message)
	  await triggerSlash("/setinput")
	`}
	for range 2 {
		out, err := Run(t.Context(), in)
		if err != nil || out.Variables != nil || !reflect.DeepEqual(out.Echo, []string{text}) || out.Input == nil || *out.Input != "" {
			t.Fatal(out, err)
		}
	}
}

func TestRunFailureIsAtomic(t *testing.T) {
	for name, in := range map[string]Input{
		"syntax":     {Content: `const "secret"`},
		"exception":  {Content: `await replaceVariables({n:1}); await triggerSlash("/echo secret"); throw new Error("secret")`},
		"missing":    {Content: `replaceVariables({n:1});eventOnButton("other",()=>{})`, Button: "absent"},
		"rejected":   {Content: `eventOnButton("go",async()=>{await triggerSlash("/setinput secret");throw "secret"})`, Button: "go"},
		"pending":    {Content: `await new Promise(()=>{})`},
		"allocation": {Content: `new Uint8Array(64*1024*1024)`},
		"scope":      {Content: `getVariables({type:"global"})`},
		"dom":        {Content: `$("#input")`},
		"command":    {Content: `await triggerSlash("/send secret")`},
		"import":     {Content: `await import("qjs:os")`},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := Run(t.Context(), in)
			if err != errFailed || !reflect.DeepEqual(out, Result{}) {
				t.Fatal(out, err)
			}
		})
	}
}

func TestRunLimits(t *testing.T) {
	if _, err := Run(t.Context(), Input{Content: strings.Repeat("x", maxInput+1)}); err != errLimit {
		t.Fatal(err)
	}
	// Check the boundary before JSON decoding, independently of the
	// interpreter's JSON.stringify performance under the race detector.
	if _, err := execute(t.Context(), `(async () => "x".repeat(262145))()`); err != errLimit {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, Input{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := Run(ctx, Input{Content: `while(true) await Promise.resolve()`}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), Input{Content: `while(true){}`}); err != errTimeout {
		t.Fatal(err)
	}
}
