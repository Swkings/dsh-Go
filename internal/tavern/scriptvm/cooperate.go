package scriptvm

import (
	"context"
	_ "embed"
	"encoding/json"
	"time"
)

// Cooperate handles one reviewed message. Separate QuickJS globals share a
// job queue but only exchange the current branch variables as JSON text.
// A callback can observe a sibling's tentative write, so a failure must
// discard the entire heap and all previews, including those of its peers.
func Cooperate(ctx context.Context, inputs []Input) ([]Result, map[string]any, error) {
	return runGroup(ctx, inputs, exchange)
}

//go:embed shared_events.js
var sharedEvents string

// ShareEvents additionally permits custom events between these guests for
// the lifetime of this receipt. No receiver survives the invocation.
func ShareEvents(ctx context.Context, inputs []Input) ([]Result, map[string]any, error) {
	return runGroup(ctx, inputs, sharedEvents+"("+exchange+")")
}

func runGroup(ctx context.Context, inputs []Input, channel string) ([]Result, map[string]any, error) {
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	vm := reactor{ctx: ctx}
	defer func() {
		if vm.module != nil {
			vm.module.Close(context.Background())
		}
	}()
	return vm.cooperate(inputs, channel)
}

// Registration runs the full body of each script. Give every body its
// own normal deadline, then bound the shared event as one invocation.
func (v *reactor) bounded(fn func() error) error {
	parent := v.ctx
	run, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	v.ctx = run
	err := fn()
	v.ctx = parent
	if parent.Err() != nil {
		return parent.Err()
	}
	if run.Err() != nil {
		return errTimeout
	}
	return err
}

// Registration can re-enter an earlier script, so script index no longer
// determines handler order. Collect private launchers only after startup and
// launch all synchronous portions before draining the shared promise queue.
const exchange = `(() => {
 let json = "null", serial = 0
 const queue = []
 function state(action, value) {
   if (action === "write" && typeof value === "string") json = value
   if (action === "deliver") {
     queue.sort((a, b) => a.rank - b.rank)
     for (const { start } of queue) start()
     return
   }
   return json
 }
 state.rank = first => ++serial * (first ? -1 : 1)
 state.enqueue = (rank, start) => { queue.push({ rank, start }) }
 return state
})()`

type participant struct {
	js, dispatch uint64
	sent         bool
}

func (v *reactor) cooperate(inputs []Input, channel string) ([]Result, map[string]any, error) {
	rt := v.start()
	home := v.call("JS_NewContext", rt)
	buf := v.call("malloc", uint64(len(channel)+1))
	if v.err != nil || home == 0 || buf == 0 {
		return nil, nil, errFailed
	}
	state := v.eval(home, buf, channel)
	peers := make([]participant, len(inputs))
	for i, in := range inputs {
		err := v.bounded(func() error {
			var err error
			peers[i], err = v.prepare(rt, buf, state, in)
			return err
		})
		if err != nil {
			return nil, nil, err
		}
	}
	var results []Result
	var variables map[string]any
	err := v.bounded(func() error {
		var err error
		results, variables, err = v.deliver(rt, buf, home, state, peers)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return results, variables, nil
}

func (v *reactor) deliver(rt, buf, home, state uint64, peers []participant) ([]Result, map[string]any, error) {
	for _, p := range peers {
		ready := v.invoke(p.js, p.dispatch, buf, "snapshot")
		if _, err := v.result(p.js, buf, ready); err != nil {
			if p.sent && err == errNoListener {
				err = errNoSentListener
			}
			return nil, nil, err
		}
	}
	v.invoke(home, state, buf, "deliver")
	if v.call("JS_HasException", home) != 0 {
		return nil, nil, errFailed
	}
	v.drain(rt, buf)
	results := make([]Result, len(peers))
	for i, p := range peers {
		done := v.invoke(p.js, p.dispatch, buf, "result")
		v.drain(rt, buf)
		var err error
		results[i], err = v.result(p.js, buf, done)
		if err != nil {
			return nil, nil, err
		}
	}
	value := v.invoke(home, state, buf, "result")
	raw, err := v.output(home, buf, value)
	if err != nil {
		return nil, nil, err
	}
	var variables map[string]any
	if json.Unmarshal(raw, &variables) != nil {
		return nil, nil, errFailed
	}
	return results, variables, nil
}

func (v *reactor) prepare(rt, buf, state uint64, in Input) (participant, error) {
	raw, err := scriptData(in, nil, false)
	if err != nil {
		return participant{}, err
	}
	data, _ := json.Marshal(raw)
	source := "shared => " + helper + "(JSON.parse(" + string(data) + "), shared)"
	js := v.call("JS_NewContext", rt)
	ptr := v.call("malloc", uint64(len(source)+1))
	if v.err != nil || js == 0 || ptr == 0 {
		return participant{}, errFailed
	}
	factory := v.eval(js, ptr, source)
	v.call("free", ptr)
	dispatch := v.invokeValue(js, factory, buf, state)
	if v.call("JS_IsFunction", js, dispatch) != 1 {
		return participant{}, errFailed
	}
	ready := v.call("JS_Call", js, dispatch, 0, 0, 0)
	v.drain(rt, buf)
	if _, err := v.result(js, buf, ready); err != nil {
		return participant{}, err
	}
	return participant{js: js, dispatch: dispatch, sent: in.MessageSent}, nil
}
