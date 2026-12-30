// Package scriptvm runs one explicitly requested Tavern Helper action. The
// caller supplies only visible messages and the selected chat's variables.
package scriptvm

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"sync"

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

type Button struct {
	Name    string `json:"name"`
	Visible bool   `json:"visible"`
}

type Input struct {
	ID, Name, Content, Button string
	ChatID                    string   `json:",omitempty"`
	CharacterName             string   `json:",omitempty"`
	PersonaName               string   `json:",omitempty"`
	MessageReceived           bool     `json:",omitempty"`
	MessageSent               bool     `json:",omitempty"`
	Buttons                   []Button `json:",omitempty"`
	Messages                  []Message
	Variables                 map[string]any
}

type Result struct {
	Variables map[string]any // nil if the script didn't write
	Echo      []string
	Input     *string
	Listening []string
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
	source, err := scriptSource(in, nil, false)
	if err != nil {
		return Result{}, err
	}
	var p Panel
	defer p.Close()
	result, err := p.invoke(ctx, source, "", false)
	if in.MessageSent && err == errNoListener {
		return Result{}, errNoSentListener
	}
	return result, err
}

func scriptData(in Input, buttons []string, listen bool) (string, error) {
	if len(in.Content) > maxInput {
		return "", errLimit
	}
	raw, err := json.Marshal(struct {
		Input
		PanelButtons []string `json:",omitempty"`
		Listen       bool     `json:",omitempty"`
	}{in, buttons, listen})
	if err != nil {
		return "", errFailed
	}
	if len(raw) > maxInput {
		return "", errLimit
	}
	return string(raw), nil
}

func scriptSource(in Input, buttons []string, listen bool) (string, error) {
	raw, err := scriptData(in, buttons, listen)
	if err != nil {
		return "", err
	}
	// Keep code and user data out of the wrapper's lexical scope, including
	// object keys such as __proto__ which have special literal semantics.
	data, _ := json.Marshal(raw)
	return helper + "(JSON.parse(" + string(data) + "))", nil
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

func decodeResult(raw []byte) (Result, error) {
	var out struct {
		Result
		NoListener bool
		Toasts     []toast
	}
	if json.Unmarshal(raw, &out) != nil {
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
