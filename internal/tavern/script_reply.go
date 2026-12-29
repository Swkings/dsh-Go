package tavern

import (
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
)

// One ordinary turn owns the opportunity. Never written to the tree, recreated
// from a message or returned by Open. Each digest includes the complete tree
// and the script's source, owner and controls as they were at publication.
type scriptReply struct {
	card, chat, receipt string
	leaf                int
	candidates          map[string]bool
	claimed             bool
}

func (run *modelTurn) offerScriptReply(ctx context.Context, chat *Chat) {
	l := run.lib
	l.mu.Lock()
	defer l.mu.Unlock()
	r := run.receipt
	if l.closed || ctx.Err() != nil || l.lastReply != r {
		return
	}
	// The model already parsed the card and preset. Without scripts, skip
	// reloading those resources and hashing the branch on every single reply.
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
	if !n.visible() || n.placement() != regexAI || strings.TrimSpace(n.text("mes")) == "" || run.t.protectedBranch(run.parent) {
		return
	}
	catalog, err := l.chatScripts(run.host, run.id, "", run.t)
	if err != nil || len(catalog.Scripts) == 0 || ctx.Err() != nil {
		return
	}
	r.candidates = make(map[string]bool, len(catalog.Scripts))
	for _, s := range catalog.Scripts {
		r.candidates[s.Digest] = true
	}
	r.leaf = run.parent
	r.receipt = rand.Text()
	chat.ScriptReply = r.receipt
}

func (r *scriptReply) matches(key scriptSelection) bool {
	return r != nil && key.button == "" && r.card == key.card && r.chat == key.chat &&
		r.receipt == key.reply && r.candidates[key.digest]
}

func (l *Library) RunReplyScript(ctx context.Context, cardID, id, digest, receipt string) (ScriptResult, error) {
	if receipt == "" {
		return ScriptResult{}, errScriptStale
	}
	return l.runScript(ctx, scriptSelection{card: cardID, chat: id, digest: digest, reply: receipt})
}
