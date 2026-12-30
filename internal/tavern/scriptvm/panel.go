package scriptvm

import (
	"context"
	"time"

	"github.com/tetratelabs/wazero/api"
)

// Panel has one owner. Calls are serialized by the library, which cancels
// the active context instead of closing the module during execution.
type Panel struct {
	module           api.Module
	rt, js, dispatch uint64
}

func StartPanel(ctx context.Context, in Input, buttons []string) (*Panel, Result, error) {
	if len(buttons) == 0 || in.Button != "" || in.MessageReceived || in.MessageSent {
		return nil, Result{}, errFailed
	}
	source, err := scriptSource(in, buttons, false)
	if err != nil {
		return nil, Result{}, err
	}
	p := new(Panel)
	out, err := p.invoke(ctx, source, "", true)
	if err != nil {
		return nil, Result{}, err
	}
	return p, out, nil
}

func (p *Panel) Press(ctx context.Context, button string) (Result, error) {
	if p.module == nil || button == "" {
		p.Close()
		return Result{}, errFailed
	}
	return p.invoke(ctx, "", button, true)
}

func (p *Panel) Close() {
	if p.module != nil {
		p.module.Close(context.Background())
		p.module = nil
	}
}

func (p *Panel) invoke(ctx context.Context, source, argument string, keep bool) (Result, error) {
	run, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := p.call(run, source, argument, keep)
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if run.Err() != nil {
		err = errTimeout
	}
	if err != nil {
		// A failed callback can have changed captured variables. Never
		// retry against a partially mutated interpreter.
		p.Close()
		return Result{}, err
	}
	return out, nil
}

func (p *Panel) call(ctx context.Context, source, argument string, keep bool) (Result, error) {
	vm := reactor{ctx: ctx, module: p.module}
	if source != "" {
		p.rt = vm.start()
		p.module = vm.module
		p.js = vm.call("JS_NewContext", p.rt)
	}
	// Scratch space is reused for the argument, job context and result size.
	buf := vm.call("malloc", uint64(max(8, len(source)+1, len(argument))))
	if vm.err != nil || p.js == 0 || buf == 0 {
		return Result{}, errFailed
	}
	var promise uint64
	if source != "" {
		value := vm.eval(p.js, buf, source)
		if keep {
			if vm.call("JS_IsFunction", p.js, value) != 1 {
				return Result{}, errFailed
			}
			p.dispatch = value
			promise = vm.call("JS_Call", p.js, p.dispatch, 0, 0, 0)
		} else {
			promise = value
		}
	} else {
		promise = vm.invoke(p.js, p.dispatch, buf, argument)
	}
	vm.drain(p.rt, buf)
	out, err := vm.result(p.js, buf, promise)
	if keep {
		vm.call("free", buf)
		if vm.err != nil {
			return Result{}, errFailed
		}
	}
	return out, err
}
