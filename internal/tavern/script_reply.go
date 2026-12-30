package tavern

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Only the latest manual send or model reply can issue an offer. The receipt
// stays in memory. Each digest binds the complete tree, script source, owner
// and controls as they were at publication.
type scriptOffer struct {
	card, chat, reply, sent string
	leaf                    int
	candidates              map[string]int
	claimed                 bool
}

func (run *modelTurn) offerScriptEvent(ctx context.Context, chat *Chat, placement int) {
	l := run.lib
	l.mu.Lock()
	defer l.mu.Unlock()
	scripts := run.issueScriptOffer(ctx, placement)
	if len(scripts) == 0 {
		return
	}
	r := run.receipt
	chat.ScriptReply, chat.ScriptSent = r.reply, r.sent
	p := l.listener
	if p == nil || !p.multi && !slices.Contains(p.guests[0].events, messageEvent(r.sent)) || !p.advance(r, scripts) {
		return
	}
	if p.multi {
		chat.ScriptContinuations = slices.Clone(p.digests)
	} else {
		chat.ScriptContinuation = p.digests[0]
	}
}

// The turn holds the library lock. Only a manual offer leaves the host.
func (run *modelTurn) issueScriptOffer(ctx context.Context, placement int) []Script {
	r, l := run.receipt, run.lib
	if r == nil || l.closed || ctx.Err() != nil || l.scriptOffer != r || placement == regexAI && run.blankReply {
		return nil
	}
	// The turn already parsed the card and preset. Without scripts, skip
	// reloading those resources and hashing the branch on every message.
	if !run.mayHaveScripts {
		root, err := l.root()
		if err != nil {
			return nil
		}
		if _, err = os.Stat(filepath.Join(root, scriptsFile)); err != nil {
			return nil
		}
	}
	n := run.t[run.parent]
	if !n.visible() || n.placement() != placement || strings.TrimSpace(n.text("mes")) == "" || run.t.protectedBranch(run.parent) {
		return nil
	}
	catalog, err := l.chatScripts(run.host, run.id, "", run.t)
	if err != nil || len(catalog.Scripts) == 0 || ctx.Err() != nil {
		return nil
	}
	r.candidates = make(map[string]int, len(catalog.Scripts))
	for i, s := range catalog.Scripts {
		r.candidates[s.Digest] = i + 1
	}
	r.leaf = run.parent
	if placement == regexAI {
		r.reply = rand.Text()
	} else {
		r.sent = rand.Text()
	}
	return catalog.Scripts
}

func (r *scriptOffer) matches(key scriptSelection) bool {
	return r.matchesList(key, []string{key.digest})
}

// One review binds a strictly ordered subset of the published catalog.
// Positions start at one so missing and repeated digests both fail.
func (r *scriptOffer) matchesList(key scriptSelection, digests []string) bool {
	if r == nil || key.button != "" || r.card != key.card || r.chat != key.chat || r.reply != key.reply || r.sent != key.sent {
		return false
	}
	last := 0
	for _, digest := range digests {
		position := r.candidates[digest]
		if position <= last {
			return false
		}
		last = position
	}
	return last > 0
}

func (l *Library) RunReplyScript(ctx context.Context, cardID, id, digest, receipt string) (ScriptResult, error) {
	if receipt == "" {
		return ScriptResult{}, errScriptStale
	}
	return l.runScript(ctx, scriptSelection{card: cardID, chat: id, digest: digest, reply: receipt})
}

func (l *Library) RunSentScript(ctx context.Context, cardID, id, digest, receipt string) (ScriptResult, error) {
	if receipt == "" {
		return ScriptResult{}, errScriptStale
	}
	return l.runScript(ctx, scriptSelection{card: cardID, chat: id, digest: digest, sent: receipt})
}
