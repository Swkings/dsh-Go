package tavern

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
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
	r := run.receipt
	if r == nil || placement == regexAI && run.blankReply {
		return
	}
	l := run.lib
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || ctx.Err() != nil || l.scriptOffer != r {
		return
	}
	// The turn already parsed the card and preset. Without scripts, skip
	// reloading those resources and hashing the branch on every message.
	if !run.mayHaveScripts {
		root, err := l.root()
		if err != nil {
			return
		}
		if _, err = os.Stat(filepath.Join(root, scriptsFile)); err != nil {
			return
		}
	}
	n := run.t[run.parent]
	if !n.visible() || n.placement() != placement || strings.TrimSpace(n.text("mes")) == "" || run.t.protectedBranch(run.parent) {
		return
	}
	catalog, err := l.chatScripts(run.host, run.id, "", run.t)
	if err != nil || len(catalog.Scripts) == 0 || ctx.Err() != nil {
		return
	}
	r.candidates = make(map[string]int, len(catalog.Scripts))
	for i, s := range catalog.Scripts {
		r.candidates[s.Digest] = i + 1
	}
	r.leaf = run.parent
	if placement == regexAI {
		r.reply = rand.Text()
		chat.ScriptReply = r.reply
	} else {
		r.sent = rand.Text()
		chat.ScriptSent = r.sent
	}
	if p := l.listener; p != nil {
		p.advance(r, catalog.Scripts, chat)
	}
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
