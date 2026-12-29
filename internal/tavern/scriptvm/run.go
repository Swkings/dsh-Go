// Package scriptvm runs one explicitly requested Tavern Helper action. The
// caller supplies only visible messages and the selected chat's variables.
package scriptvm

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"sync"
	"time"

	quickjs "github.com/aperturerobotics/go-quickjs-wasi-reactor"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

type Message struct {
	Name    string `json:"name"`
	Role    string `json:"role"`
	Message string `json:"message"`
}

type Input struct {
	ID, Name, Content, Button string
	MessageReceived           bool `json:",omitempty"`
	MessageSent               bool `json:",omitempty"`
	Messages                  []Message
	Variables                 map[string]any
}

type Result struct {
	Variables map[string]any // nil if the script didn't write
	Echo      []string
	Input     *string
}

const (
	maxInput  = 1 << 20
	maxOutput = 256 << 10
)

var (
	errLimit          = errors.New("tavern/script-limit")
	errTimeout        = errors.New("tavern/script-timeout")
	errFailed         = errors.New("tavern/script-failed")
	errNoListener     = errors.New("tavern/script-no-listener")
	errNoSentListener = errors.New("tavern/script-no-sent-listener")
)

//go:embed helper.js
var helper string

func Run(ctx context.Context, in Input) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if in.MessageReceived && in.MessageSent || (in.MessageReceived || in.MessageSent) && in.Button != "" {
		return Result{}, errFailed
	}
	if len(in.Content) > maxInput {
		return Result{}, errLimit
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return Result{}, errFailed
	}
	if len(raw) > maxInput {
		return Result{}, errLimit
	}
	// Keep code and user data out of the wrapper's lexical scope, including
	// object keys such as __proto__ which have special literal semantics.
	data, _ := json.Marshal(string(raw))
	run, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	result, err := execute(run, helper+"(JSON.parse("+string(data)+"))")
	if ctx.Err() != nil {
		return Result{}, ctx.Err()
	}
	if run.Err() != nil {
		return Result{}, errTimeout
	}
	if in.MessageSent && err == errNoListener {
		return Result{}, errNoSentListener
	}
	return result, err
}

// Share the decoded QuickJS interpreter, never a JS heap or script.
var engine = sync.OnceValues(func() (wazero.Runtime, wazero.CompiledModule) {
	// No JIT, inherited descriptors, filesystem mounts, env, args or host
	// callbacks. Neither the std/os modules nor a module loader are installed.
	ctx := context.Background()
	cfg := wazero.NewRuntimeConfigInterpreter().WithMemoryLimitPages(512).WithCloseOnContextDone(true)
	r := wazero.NewRuntimeWithConfig(ctx, cfg)
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, r); err != nil {
		r.Close(ctx)
		return nil, nil
	}
	code, err := r.CompileModule(ctx, quickjs.QuickJSWASM)
	if err != nil {
		r.Close(ctx)
		return nil, nil
	}
	return r, code
})

func execute(ctx context.Context, source string) (Result, error) {
	r, code := engine()
	if r == nil {
		return Result{}, errFailed
	}
	mod, err := r.InstantiateModule(ctx, code, wazero.NewModuleConfig().WithName("").WithStartFunctions("_initialize"))
	if err != nil {
		return Result{}, errFailed
	}
	defer mod.Close(context.Background())
	vm := reactor{ctx: ctx, module: mod}
	rt := vm.call("JS_NewRuntime")
	vm.call("JS_SetMemoryLimit", rt, 16<<20)
	vm.call("JS_SetMaxStackSize", rt, 256<<10)
	js := vm.call("JS_NewContext", rt)
	// Reuse the start of the source buffer for the job context pointer
	// and UTF-8 byte count after JS_Eval consumes the NUL-terminated text.
	buf := vm.call("malloc", uint64(len(source))+1)
	end := buf + uint64(len(source))
	mem := mod.Memory()
	if vm.err != nil || js == 0 || buf == 0 || !mem.WriteString(uint32(buf), source+"\x00") {
		return Result{}, errFailed
	}
	promise := vm.call("JS_Eval", js, buf, uint64(len(source)), end, 0)
	for {
		n := vm.call("JS_ExecutePendingJob", rt, buf)
		if n == 0 {
			break
		}
		if n != 1 {
			return Result{}, errFailed
		}
	}
	// Without asynchronous host APIs an empty queue cannot make further
	// progress. Never stringify a rejection, exception, or WASM trap.
	if vm.call("JS_PromiseState", js, promise) != 1 {
		return Result{}, errFailed
	}
	value := vm.call("JS_PromiseResult", js, promise)
	ptr := vm.call("JS_ToCStringLen2", js, buf, value, 0)
	size, ok := mem.ReadUint32Le(uint32(buf))
	if vm.err != nil || ptr == 0 || !ok {
		return Result{}, errFailed
	}
	if size > maxOutput {
		return Result{}, errLimit
	}
	raw, ok := mem.Read(uint32(ptr), size)
	var out struct {
		Result
		NoListener bool
		Toasts     []toast
	}
	if !ok || json.Unmarshal(raw, &out) != nil {
		return Result{}, errFailed
	}
	if out.NoListener {
		return Result{}, errNoListener
	}
	notice, err := lastToast(out.Toasts)
	if err != nil {
		return Result{}, err
	}
	if notice != "" {
		out.Echo = append(out.Echo, notice)
	}
	return out.Result, nil
}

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
