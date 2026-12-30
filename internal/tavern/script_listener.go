package tavern

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

type ScriptListenerResult struct {
	Result   ScriptResult `json:"result"`
	Retained bool         `json:"retained"`
	Chat     *Chat        `json:"chat,omitempty"`
}

type ScriptListenersResult struct {
	Results []ScriptListenerItem `json:"results"`
	Chat    *Chat                `json:"chat,omitempty"`
}

type ScriptListenerItem struct {
	Digest   string       `json:"digest"`
	Result   ScriptResult `json:"result"`
	Retained bool         `json:"retained"`
	Skipped  bool         `json:"skipped,omitempty"`
	Error    string       `json:"error,omitempty"`
}

type listenerGuest struct {
	events []string
	vm     *scriptvm.Listener
}

type scriptCooperation func(context.Context, []scriptvm.Input) ([]scriptvm.Result, map[string]any, error)

// The receipt, cancellation and branch belong to the entire reviewed list.
// A list remains a list even after only one guest is left.
type activeScriptListener struct {
	id          string
	multi       bool
	cooperation scriptCooperation
	key         scriptSelection
	digests     []string
	guests      []listenerGuest
	branch      [32]byte
	cancel      context.CancelFunc
}

// Keep the interpreters only across the immediately following turn. Editing,
// skipping an offer or moving to a different chat breaks the chain.
func (l *Library) nextScriptTurn(card, chat string, t tree) {
	l.stopScriptPanel()
	if p := l.listener; p != nil && (p.cancel != nil || p.key.card != card || p.key.chat != chat ||
		!l.scriptOffer.claimed || p.branch != sha256.Sum256(encoded(t))) {
		l.stopScriptListener()
	}
	l.scriptOffer = &scriptOffer{card: card, chat: chat}
}

func messageEvent(sent string) string {
	if sent != "" {
		return "MESSAGE_SENT"
	}
	return "MESSAGE_RECEIVED"
}

// Recompute each candidate with the previous branch. Only a change to the
// branch by this turn may advance all reviewed sources, in their original order.
func (p *activeScriptListener) advance(r *scriptOffer, scripts []Script) bool {
	var next []string
	for _, s := range scripts {
		if s.digest(r.card, r.chat, p.branch) != p.digests[len(next)] {
			continue
		}
		next = append(next, s.Digest)
		if len(next) == len(p.digests) {
			p.digests, p.key.reply, p.key.sent = next, r.reply, r.sent
			return true
		}
	}
	return false
}

func (p *activeScriptListener) close() {
	for _, guest := range p.guests {
		if guest.vm != nil {
			guest.vm.Close()
		}
	}
}

func (l *Library) stopScriptListener() {
	p := l.listener
	if p == nil {
		return
	}
	l.listener = nil
	if p.cancel != nil {
		// The caller owns all guests until the current invocation returns.
		p.cancel()
	} else {
		p.close()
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

func (l *Library) beginListener(ctx context.Context, cancel context.CancelFunc, request *activeScriptListener, resume bool, owner *modelTurn) (*activeScriptListener, []scriptvm.Input, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || ctx.Err() != nil {
		return nil, nil, context.Canceled
	}
	key := request.key
	if request.id == "" || (key.reply == "") == (key.sent == "") || !l.scriptOffer.matchesList(key, request.digests) || l.scriptOffer.claimed {
		return nil, nil, errScriptStale
	}
	p := l.listener
	if resume {
		if p == nil || p.id != request.id || p.multi != request.multi || p.key != key || !slices.Equal(p.digests, request.digests) {
			return nil, nil, errScriptStale
		}
	} else {
		if p != nil && p.id == request.id {
			return nil, nil, errScriptStale
		}
		l.stopScriptListener()
		p = request
		p.guests = make([]listenerGuest, len(p.digests))
	}
	l.scriptOffer.claimed = true
	l.stopScriptPanel()
	scripts, t, _, err := l.selectedScripts(key, p.digests, owner)
	if err != nil {
		l.stopScriptListener()
		return nil, nil, err
	}
	in, err := t.scriptContext(key)
	if err != nil {
		l.stopScriptListener()
		return nil, nil, err
	}
	inputs := make([]scriptvm.Input, len(scripts))
	for i, s := range scripts {
		inputs[i] = s.withSource(in)
	}
	p.cancel = cancel
	l.listener = p
	return p, inputs, nil
}

func (l *Library) ListenScript(ctx context.Context, cardID, id, digest, listenerID, reply, sent string, resume bool) (ScriptListenerResult, error) {
	key := scriptSelection{card: cardID, chat: id, reply: reply, sent: sent}
	response, err := l.listen(ctx, &activeScriptListener{id: listenerID, key: key, digests: []string{digest}}, resume, nil)
	if err != nil {
		return ScriptListenerResult{}, err
	}
	item := response.Results[0]
	return ScriptListenerResult{Result: item.Result, Retained: item.Retained, Chat: response.Chat}, nil
}

func (l *Library) ListenScripts(ctx context.Context, cardID, id string, digests []string, listenerID, reply, sent string, resume bool) (ScriptListenersResult, error) {
	key := scriptSelection{card: cardID, chat: id, reply: reply, sent: sent}
	return l.reviewScripts(ctx, &activeScriptListener{id: listenerID, key: key, multi: true}, digests, resume)
}

func (l *Library) CooperateScripts(ctx context.Context, cardID, id string, digests []string, listenerID, reply, sent string) (ScriptListenersResult, error) {
	key := scriptSelection{card: cardID, chat: id, reply: reply, sent: sent}
	return l.reviewScripts(ctx, &activeScriptListener{id: listenerID, key: key, multi: true, cooperation: scriptvm.Cooperate}, digests, false)
}

func (l *Library) ShareScriptEvents(ctx context.Context, cardID, id string, digests []string, listenerID, reply, sent string) (ScriptListenersResult, error) {
	key := scriptSelection{card: cardID, chat: id, reply: reply, sent: sent}
	return l.reviewScripts(ctx, &activeScriptListener{id: listenerID, key: key, multi: true, cooperation: scriptvm.ShareEvents}, digests, false)
}

func (l *Library) reviewScripts(ctx context.Context, request *activeScriptListener, digests []string, resume bool) (ScriptListenersResult, error) {
	if request.cooperation != nil && len(digests) < 2 {
		return ScriptListenersResult{}, errScriptStale
	}
	// Each retained interpreter can grow to 32 MiB of linear memory. Keep
	// at most 128 MiB across this foreground group and never trim a review.
	if len(digests) > 4 {
		return ScriptListenersResult{}, errors.New("tavern/script-limit")
	}
	request.digests = slices.Clone(digests)
	return l.listen(ctx, request, resume, nil)
}
