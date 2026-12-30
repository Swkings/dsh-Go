package tavern

import (
	"context"
	"crypto/sha256"
	"reflect"
	"slices"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

type listenerTurn struct {
	items         []ScriptListenerItem
	before, after map[string]any
}

func (l *Library) listen(ctx context.Context, request *activeScriptListener, resume bool, owner *modelTurn) (ScriptListenersResult, error) {
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	p, inputs, err := l.beginListener(run, cancel, request, resume, owner)
	if err != nil {
		return ScriptListenersResult{}, err
	}
	turn, err := p.dispatch(run, inputs)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.listener != p {
		p.close()
		return ScriptListenersResult{}, errScriptStale
	}
	p.cancel = nil
	var response ScriptListenersResult
	if err == nil {
		response, err = l.finishListener(run, p, turn, owner)
	}
	if err != nil || len(p.guests) == 0 {
		l.stopScriptListener()
	}
	return response, err
}

// Keep guest failures local, but never expose a JS exception or a WASM trap.
func listenerError(err error) string {
	switch code := err.Error(); code {
	case "tavern/script-no-listener", "tavern/script-no-sent-listener", "tavern/script-limit", "tavern/script-timeout":
		return code
	default:
		return "tavern/script-failed"
	}
}

// Each guest receives a fresh visible snapshot and only the last successful
// variable state. Nothing is published until the entire review is rechecked.
func (p *activeScriptListener) dispatch(ctx context.Context, inputs []scriptvm.Input) (listenerTurn, error) {
	turn := listenerTurn{items: make([]ScriptListenerItem, len(inputs)), before: inputs[0].Variables}
	turn.after = turn.before
	if p.cooperation != nil {
		results, variables, err := p.cooperation(ctx, inputs)
		if err != nil {
			return listenerTurn{}, err
		}
		if variables != nil {
			turn.after = variables
		}
		changed := !reflect.DeepEqual(turn.after, turn.before)
		for i, out := range results {
			turn.items[i] = ScriptListenerItem{Digest: p.digests[i], Result: ScriptResult{
				Echoes: out.Echo, Input: out.Input, Changed: changed && out.Variables != nil,
			}}
		}
		return turn, ctx.Err()
	}
	for i, in := range inputs {
		if err := ctx.Err(); err != nil {
			return listenerTurn{}, err
		}
		guest := &p.guests[i]
		item := &turn.items[i]
		item.Digest = p.digests[i]
		item.Result.Echoes = []string{}
		in.Variables = turn.after
		var out scriptvm.Result
		var err error
		switch {
		case guest.vm == nil:
			guest.vm, out, err = scriptvm.StartListener(ctx, in)
		case !slices.Contains(guest.events, messageEvent(p.key.sent)):
			item.Skipped, item.Retained = true, true
			continue
		default:
			out, err = guest.vm.Dispatch(ctx, in)
		}
		if err != nil {
			if !p.multi || ctx.Err() != nil {
				return listenerTurn{}, err
			}
			item.Error = listenerError(err)
			continue
		}
		if out.Variables != nil && !reflect.DeepEqual(out.Variables, turn.after) {
			turn.after = out.Variables
			item.Result.Changed = true
		}
		item.Result.Input = out.Input
		if out.Echo != nil {
			item.Result.Echoes = out.Echo
		}
		guest.events = out.Listening
		item.Retained = slices.Contains(out.Listening, "MESSAGE_SENT") || slices.Contains(out.Listening, "MESSAGE_RECEIVED")
	}
	return turn, ctx.Err()
}

func (l *Library) finishListener(ctx context.Context, p *activeScriptListener, turn listenerTurn, owner *modelTurn) (ScriptListenersResult, error) {
	scripts, t, path, err := l.selectedScripts(p.key, p.digests, owner)
	if err != nil {
		return ScriptListenersResult{}, err
	}
	changed, err := t.setScriptVariables(turn.before, turn.after)
	if err != nil {
		return ScriptListenersResult{}, err
	}
	response := ScriptListenersResult{Results: turn.items}
	if changed && owner == nil {
		// Preview the updated display before publishing. Open would revoke
		// the listener, and regex replacements can depend on these variables.
		chat, err := l.displayChat(p.key.card, p.key.chat, t, nil)
		if err != nil {
			return ScriptListenersResult{}, err
		}
		response.Chat = &chat
	}
	if err := ctx.Err(); err != nil {
		return ScriptListenersResult{}, err
	}
	if changed {
		if err := t.saveScriptVariables(path); err != nil {
			return ScriptListenersResult{}, err
		}
		if owner != nil {
			// Preserve the turn's live world state. Only these two fields
			// changed in the saved tree, at its current leaf.
			owner.t[0].Revision = t[0].Revision
			owner.t[owner.parent].Row["extra"] = t[owner.parent].Row["extra"]
		} else {
			chat, err := response.Chat.stored(path, nil)
			if err != nil {
				return ScriptListenersResult{}, err
			}
			response.Chat = &chat
		}
	}
	p.branch = sha256.Sum256(encoded(t))
	var guests []listenerGuest
	var digests []string
	for i, item := range turn.items {
		if item.Retained {
			guests = append(guests, p.guests[i])
			digests = append(digests, scripts[i].digest(p.key.card, p.key.chat, p.branch))
		} else if vm := p.guests[i].vm; vm != nil {
			vm.Close()
		}
	}
	p.guests, p.digests = guests, digests
	return response, nil
}
