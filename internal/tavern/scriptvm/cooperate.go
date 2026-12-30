package scriptvm

import (
	"context"
	"encoding/json"
	"time"
)

// Cooperate handles one reviewed message. Separate QuickJS globals share a
// job queue but only exchange the current branch variables as JSON text.
// A callback can observe a sibling's tentative write, so a failure must
// discard the entire heap and all previews, including those of its peers.
func Cooperate(ctx context.Context, inputs []Input) ([]Result, map[string]any, error) {
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	vm := reactor{ctx: ctx}
	defer func() {
		if vm.module != nil {
			vm.module.Close(context.Background())
		}
	}()
	return vm.cooperate(inputs)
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

// This closure belongs to a separate context, outside the scripts' globals.
// It accepts only primitive strings and exposes no callbacks to the guests.
const exchange = `(() => {
 let json = "null"
 return value => {
   if (typeof value === "string") json = value
   return json
 }
})()`

type participant struct {
	js, dispatch, first, rest uint64
}

func (v *reactor) cooperate(inputs []Input) ([]Result, map[string]any, error) {
	rt := v.start()
	home := v.call("JS_NewContext", rt)
	buf := v.call("malloc", uint64(len(exchange)+1))
	if v.err != nil || home == 0 || buf == 0 {
		return nil, nil, errFailed
	}
	state := v.eval(home, buf, exchange)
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
	// Every makeFirst is a prepend. Local order is already resolved in
	// helper.js. Start all synchronous portions before running any promise job.
	for i := len(peers) - 1; i >= 0; i-- {
		p := &peers[i]
		p.first = v.invoke(p.js, p.dispatch, buf, "first")
	}
	for i := range peers {
		p := &peers[i]
		p.rest = v.invoke(p.js, p.dispatch, buf, "rest")
	}
	v.drain(rt, buf)
	results := make([]Result, len(peers))
	for i, p := range peers {
		if v.call("JS_PromiseState", p.js, p.first) != 1 || v.call("JS_PromiseState", p.js, p.rest) != 1 {
			return nil, nil, errFailed
		}
		done := v.invoke(p.js, p.dispatch, buf, "result")
		v.drain(rt, buf)
		var err error
		results[i], err = v.result(p.js, buf, done)
		if err != nil {
			return nil, nil, err
		}
	}
	value := v.call("JS_Call", home, state, 0, 0, 0)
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
		if in.MessageSent && err == errNoListener {
			err = errNoSentListener
		}
		return participant{}, err
	}
	return participant{js: js, dispatch: dispatch}, nil
}
