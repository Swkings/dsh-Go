package scriptvm

import (
	"context"
	"time"

	"github.com/tetratelabs/wazero"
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
	if source != "" {
		r, code := engine()
		if r == nil {
			return Result{}, errFailed
		}
		mod, err := r.InstantiateModule(ctx, code, wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
		if err != nil {
			return Result{}, errFailed
		}
		p.module = mod
	}
	vm := reactor{ctx: ctx, module: p.module}
	if source != "" {
		p.rt = vm.call("JS_NewRuntime")
		vm.call("JS_SetMemoryLimit", p.rt, 16<<20)
		vm.call("JS_SetMaxStackSize", p.rt, 256<<10)
		p.js = vm.call("JS_NewContext", p.rt)
	}
	// Scratch space is reused for the argument, job context and result size.
	buf := vm.call("malloc", uint64(max(8, len(source)+1, len(argument))))
	if vm.err != nil || p.js == 0 || buf == 0 {
		return Result{}, errFailed
	}
	mem := p.module.Memory()
	var promise uint64
	if source != "" {
		if !mem.WriteString(uint32(buf), source+"\x00") {
			return Result{}, errFailed
		}
		end := buf + uint64(len(source))
		value := vm.call("JS_Eval", p.js, buf, uint64(len(source)), end, 0)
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
		if !mem.WriteString(uint32(buf), argument) {
			return Result{}, errFailed
		}
		arg := vm.call("JS_NewStringLen", p.js, buf, uint64(len(argument)))
		if vm.err != nil || vm.call("JS_HasException", p.js) != 0 || !mem.WriteUint64Le(uint32(buf), arg) {
			return Result{}, errFailed
		}
		promise = vm.call("JS_Call", p.js, p.dispatch, 0, 1, buf)
		vm.call("JS_FreeValue", p.js, arg)
	}
	for {
		n := vm.call("JS_ExecutePendingJob", p.rt, buf)
		if n == 0 {
			break
		}
		if n != 1 {
			return Result{}, errFailed
		}
	}
	// Without asynchronous host APIs an empty queue cannot make further
	// progress. Never stringify a rejection, exception, or WASM trap.
	if vm.call("JS_PromiseState", p.js, promise) != 1 {
		return Result{}, errFailed
	}
	value := vm.call("JS_PromiseResult", p.js, promise)
	ptr := vm.call("JS_ToCStringLen2", p.js, buf, value, 0)
	size, ok := mem.ReadUint32Le(uint32(buf))
	if vm.err != nil || ptr == 0 || !ok {
		return Result{}, errFailed
	}
	if size > maxOutput {
		return Result{}, errLimit
	}
	raw, ok := mem.Read(uint32(ptr), size)
	if !ok {
		return Result{}, errFailed
	}
	out, err := decodeResult(raw)
	if keep {
		vm.call("JS_FreeCString", p.js, ptr)
		vm.call("JS_FreeValue", p.js, value)
		vm.call("JS_FreeValue", p.js, promise)
		vm.call("free", buf)
		if vm.err != nil {
			return Result{}, errFailed
		}
	}
	return out, err
}
