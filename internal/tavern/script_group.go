package tavern

import (
	"context"
	"slices"
)

// The foreground client opts into this path for exactly one turn. An ordinary
// GroupSend never runs a guest, even when the user retained it for manual review.
func (l *Library) GroupSendWithListener(ctx context.Context, cardID, id, text, speakerID, listenerID string, channel, helper Channel, emit func(GroupProgress)) (ScriptListenersResult, error) {
	scripts := groupScripts{id: listenerID, results: []ScriptListenerItem{}}
	chat, err := l.groupSend(ctx, cardID, id, text, speakerID, channel, helper, emit, &scripts)
	if err != nil {
		return ScriptListenersResult{}, err
	}
	return ScriptListenersResult{Chat: &chat, Results: scripts.results}, nil
}

type groupScripts struct {
	id      string
	owner   *activeScriptListener
	results []ScriptListenerItem
}

func (s *groupScripts) attach(run *modelTurn) {
	l := run.lib
	l.mu.Lock()
	defer l.mu.Unlock()
	if p := l.listener; p != nil && p.id == s.id && run.receipt != nil && l.scriptOffer == run.receipt {
		s.owner = p
	}
}

// Release on an interrupted model request before giving up the busy slot.
// Closing by ID afterwards could revoke a replacement on another branch.
func (s *groupScripts) finish(l *Library, err error) {
	if s.owner == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.listener != s.owner {
		// The final progress callback may also have revoked consent.
		s.results = []ScriptListenerItem{}
	} else if err != nil {
		l.stopScriptListener()
	}
}

// The previous callback may have changed the branch and retired some guests.
// A different foreground listener must never inherit a running model request.
func (s *groupScripts) prepare(ctx context.Context, run *modelTurn, placement int) *activeScriptListener {
	p := s.owner
	l := run.lib
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.listener != p || l.scriptOffer != run.receipt {
		return nil
	}
	if run.receipt.claimed {
		run.receipt = &scriptOffer{card: run.host, chat: run.id}
		l.scriptOffer = run.receipt
	}
	if !p.advance(run.receipt, run.issueScriptOffer(ctx, placement)) {
		l.stopScriptListener()
		return nil
	}
	return &activeScriptListener{id: p.id, multi: p.multi, key: p.key, digests: slices.Clone(p.digests)}
}

func (s *groupScripts) deliver(ctx context.Context, run *modelTurn, placement int) {
	if s.owner == nil {
		return
	}
	request := s.prepare(ctx, run, placement)
	if request == nil {
		s.owner = nil
		s.results = []ScriptListenerItem{}
		return
	}
	next, err := run.lib.listen(ctx, request, true, run)
	if err != nil {
		// Model writes are independent. A failed script never retries or
		// rolls back a speaker, and the next speaker can still respond.
		s.finish(run.lib, err)
		s.owner = nil
		s.results = []ScriptListenerItem{}
		if !request.multi && err != errScriptStale && ctx.Err() == nil && err != context.Canceled {
			s.results = []ScriptListenerItem{{Digest: request.digests[0], Error: listenerError(err), Result: ScriptResult{Echoes: []string{}}}}
		}
		return
	}
	s.merge(next.Results)
}

// Preserve the order used by the original consent screen, including retired
// guests. Keep at most one preview per guest, not a transcript per speaker.
func (s *groupScripts) merge(items []ScriptListenerItem) {
	if len(s.results) == 0 {
		s.results = items
	} else {
		for i, previous := range s.results {
			if previous.Retained {
				if !items[0].Skipped {
					s.results[i] = items[0]
				}
				items = items[1:]
			}
		}
	}
	for _, item := range s.results {
		if item.Retained {
			return
		}
	}
	s.owner = nil
}
