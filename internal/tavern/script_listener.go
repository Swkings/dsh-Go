package tavern

import (
	"context"
	"crypto/sha256"
	"slices"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

type ScriptListenerResult struct {
	Result   ScriptResult `json:"result"`
	Retained bool         `json:"retained"`
	Chat     *Chat        `json:"chat,omitempty"`
}

type activeScriptListener struct {
	id     string
	key    scriptSelection
	branch [32]byte
	events []string
	vm     *scriptvm.Listener
	cancel context.CancelFunc
}

// Keep the interpreter only across the immediately following turn. Editing,
// skipping an offer or moving to a different chat breaks the chain.
func (l *Library) nextScriptTurn(card, chat string, t tree) {
	l.stopScriptPanel()
	if p := l.listener; p != nil && (p.cancel != nil || p.key.card != card || p.key.chat != chat ||
		!l.scriptOffer.claimed || p.branch != sha256.Sum256(encoded(t))) {
		l.stopScriptListener()
	}
	l.scriptOffer = &scriptOffer{card: card, chat: chat}
}

// Recompute each candidate with the previous branch. Only a change to the
// branch by this turn may advance the exact source and owner under review.
func (p *activeScriptListener) advance(r *scriptOffer, scripts []Script) string {
	event := "MESSAGE_RECEIVED"
	if r.sent != "" {
		event = "MESSAGE_SENT"
	}
	if !slices.Contains(p.events, event) {
		return ""
	}
	for _, s := range scripts {
		if s.digest(r.card, r.chat, p.branch) == p.key.digest {
			p.key.digest, p.key.reply, p.key.sent = s.Digest, r.reply, r.sent
			return s.Digest
		}
	}
	return ""
}

func (l *Library) stopScriptListener() {
	p := l.listener
	if p == nil {
		return
	}
	l.listener = nil
	if p.cancel != nil {
		p.cancel()
	} else if p.vm != nil {
		p.vm.Close()
	}
}

func (l *Library) CloseScriptListener(listenerID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.listener != nil && l.listener.id == listenerID {
		l.stopScriptListener()
	}
	return nil
}

func (l *Library) beginListener(ctx context.Context, cancel context.CancelFunc, key scriptSelection, id string, resume bool) (*activeScriptListener, scriptvm.Input, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || ctx.Err() != nil {
		return nil, scriptvm.Input{}, context.Canceled
	}
	p := l.listener
	if id == "" || (key.reply == "") == (key.sent == "") || !l.scriptOffer.matches(key) || l.scriptOffer.claimed {
		return nil, scriptvm.Input{}, errScriptStale
	}
	if resume {
		if p == nil || p.id != id || p.key != key {
			return nil, scriptvm.Input{}, errScriptStale
		}
	} else {
		if p != nil && p.id == id {
			return nil, scriptvm.Input{}, errScriptStale
		}
		l.stopScriptListener()
		p = &activeScriptListener{id: id, key: key}
	}
	l.scriptOffer.claimed = true
	l.stopScriptPanel()
	s, t, _, err := l.selectedScript(key)
	if err != nil {
		l.stopScriptListener()
		return nil, scriptvm.Input{}, err
	}
	in, err := t.scriptSnapshot(s, key)
	if err != nil {
		l.stopScriptListener()
		return nil, scriptvm.Input{}, err
	}
	p.cancel = cancel
	l.listener = p
	return p, in, nil
}

func (l *Library) ListenScript(ctx context.Context, cardID, id, digest, listenerID, reply, sent string, resume bool) (ScriptListenerResult, error) {
	key := scriptSelection{card: cardID, chat: id, digest: digest, reply: reply, sent: sent}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	p, in, err := l.beginListener(run, cancel, key, listenerID, resume)
	if err != nil {
		return ScriptListenerResult{}, err
	}
	vm := p.vm
	var out scriptvm.Result
	if resume {
		out, err = vm.Dispatch(run, in)
	} else {
		vm, out, err = scriptvm.StartListener(run, in)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.listener != p {
		if vm != nil {
			vm.Close()
		}
		return ScriptListenerResult{}, errScriptStale
	}
	p.vm, p.cancel = vm, nil
	if err == nil {
		err = run.Err()
	}
	var response ScriptListenerResult
	if err == nil {
		response, err = l.finishListener(p, in.Variables, out)
	}
	if !response.Retained {
		l.stopScriptListener()
	}
	return response, err
}

func (l *Library) finishListener(p *activeScriptListener, before map[string]any, out scriptvm.Result) (ScriptListenerResult, error) {
	s, t, path, err := l.selectedScript(p.key)
	if err != nil {
		return ScriptListenerResult{}, err
	}
	result, err := t.commitScript(path, before, out)
	if err != nil {
		return ScriptListenerResult{}, err
	}
	response := ScriptListenerResult{Result: result}
	if result.Changed {
		// Open would invalidate the listener. Return the current display
		// including regex replacements that depend on the saved variables.
		chat, err := l.storedChat(path, p.key.card, p.key.chat, t, nil)
		if err != nil {
			return ScriptListenerResult{}, err
		}
		response.Chat = &chat
	}
	p.events = out.Listening
	response.Retained = slices.Contains(p.events, "MESSAGE_SENT") || slices.Contains(p.events, "MESSAGE_RECEIVED")
	if response.Retained {
		p.branch = sha256.Sum256(encoded(t))
		p.key.digest = s.digest(p.key.card, p.key.chat, p.branch)
	}
	return response, nil
}
