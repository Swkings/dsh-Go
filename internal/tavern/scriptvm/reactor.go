package scriptvm

import (
	"context"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// A trap invalidates the instance. The entire guest heap is released on
// module close, so no guest destructors run after an error or timeout.
type reactor struct {
	ctx    context.Context
	module api.Module
	err    error
}

func (v *reactor) call(name string, args ...uint64) uint64 {
	if v.err != nil {
		return 0
	}
	values, err := v.module.ExportedFunction(name).Call(v.ctx, args...)
	v.err = err
	if len(values) == 0 {
		return 0
	}
	return values[0]
}

func (v *reactor) start() uint64 {
	r, code := engine()
	if r == nil {
		v.err = errFailed
		return 0
	}
	v.module, v.err = r.InstantiateModule(v.ctx, code, wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
	rt := v.call("JS_NewRuntime")
	v.call("JS_SetMemoryLimit", rt, 16<<20)
	v.call("JS_SetMaxStackSize", rt, 256<<10)
	return rt
}

func (v *reactor) eval(js, buf uint64, source string) uint64 {
	if v.err != nil || !v.module.Memory().WriteString(uint32(buf), source+"\x00") {
		v.err = errFailed
		return 0
	}
	end := buf + uint64(len(source))
	value := v.call("JS_Eval", js, buf, uint64(len(source)), end, 0)
	if v.call("JS_HasException", js) != 0 {
		v.err = errFailed
	}
	return value
}

func (v *reactor) invoke(js, fn, buf uint64, argument string) uint64 {
	if v.err != nil || !v.module.Memory().WriteString(uint32(buf), argument) {
		v.err = errFailed
		return 0
	}
	arg := v.call("JS_NewStringLen", js, buf, uint64(len(argument)))
	value := v.invokeValue(js, fn, buf, arg)
	v.call("JS_FreeValue", js, arg)
	return value
}

func (v *reactor) invokeValue(js, fn, buf, arg uint64) uint64 {
	if v.err != nil || v.call("JS_HasException", js) != 0 || !v.module.Memory().WriteUint64Le(uint32(buf), arg) {
		v.err = errFailed
		return 0
	}
	return v.call("JS_Call", js, fn, 0, 1, buf)
}

func (v *reactor) drain(rt, buf uint64) {
	for {
		switch v.call("JS_ExecutePendingJob", rt, buf) {
		case 0:
			return
		case 1:
			continue
		default:
			v.err = errFailed
			return
		}
	}
}

// Without asynchronous host APIs an empty queue cannot make further progress.
// Never stringify a rejection, exception or WASM trap.
func (v *reactor) result(js, buf, promise uint64) (Result, error) {
	if v.call("JS_PromiseState", js, promise) != 1 {
		return Result{}, errFailed
	}
	value := v.call("JS_PromiseResult", js, promise)
	raw, err := v.output(js, buf, value)
	if err != nil {
		return Result{}, err
	}
	out, err := decodeResult(raw)
	v.call("JS_FreeValue", js, value)
	v.call("JS_FreeValue", js, promise)
	if v.err != nil {
		return Result{}, errFailed
	}
	return out, err
}

func (v *reactor) output(js, buf, value uint64) ([]byte, error) {
	ptr := v.call("JS_ToCStringLen2", js, buf, value, 0)
	if v.err != nil || ptr == 0 {
		return nil, errFailed
	}
	mem := v.module.Memory()
	size, ok := mem.ReadUint32Le(uint32(buf))
	if !ok {
		return nil, errFailed
	}
	if size > maxOutput {
		return nil, errLimit
	}
	raw, ok := mem.Read(uint32(ptr), size)
	if !ok {
		return nil, errFailed
	}
	data := append([]byte(nil), raw...)
	v.call("JS_FreeCString", js, ptr)
	return data, nil
}
