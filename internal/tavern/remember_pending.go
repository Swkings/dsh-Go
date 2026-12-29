package tavern

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

type rememberCandidate struct {
	id       string
	text     string
	keywords []string
}

// Dart checks UTF-16 length and preserves whitespace and duplicate keywords.
// Read exact member names so a repeated field cannot replace an earlier one.
func parseRememberCandidate(raw []byte) (rememberCandidate, bool) {
	var c rememberCandidate
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return c, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if open, _ := d.Token(); open != json.Delim('{') {
		return c, false
	}
	for d.More() {
		key, _ := d.Token()
		switch key {
		case "text":
			if c.text != "" || d.Decode(&c.text) != nil || c.text == "" || utf16Length(c.text) > 4096 || privacy.Sensitive(c.text) {
				return rememberCandidate{}, false
			}
		case "keywords":
			if c.keywords != nil || d.Decode(&c.keywords) != nil || len(c.keywords) == 0 || len(c.keywords) > 16 {
				return rememberCandidate{}, false
			}
			for _, word := range c.keywords {
				if word == "" || utf16Length(word) > 128 || privacy.Sensitive(word) {
					return rememberCandidate{}, false
				}
			}
		default:
			return rememberCandidate{}, false
		}
	}
	return c, c.text != "" && c.keywords != nil
}

// The tree header is private. A portable message can neither opt into
// collection nor make a migrated memory visible in the proposal manager.
type rememberCollection struct {
	Enabled  bool
	Revision uint64
	Pending  []RememberProposal `json:",omitempty"`
	Local    map[string]bool    `json:",omitempty"`
}

type RememberProposal struct {
	ID       string   `json:"id"`
	Source   int      `json:"source"`
	Text     string   `json:"text"`
	Keywords []string `json:"keywords"`
}

type RememberPanel struct {
	Enabled   bool               `json:"enabled"`
	Revision  string             `json:"revision"`
	Proposals []RememberProposal `json:"proposals"`
	Facts     []RememberProposal `json:"facts"`
}

func (t tree) rememberEnabled() bool {
	return t[0].Remember != nil && t[0].Remember.Enabled
}

func (t tree) rememberCount() int {
	if !t.rememberEnabled() || len(t[0].Remember.Pending) == 0 {
		return 0
	}
	path := t.rememberPath()
	count := 0
	for _, p := range t[0].Remember.Pending {
		if path[p.Source] {
			count++
		}
	}
	return count
}

func (t tree) rememberPath() map[int]bool {
	leaf := t.leaf()
	if t.protectedBranch(leaf) {
		return nil
	}
	path := map[int]bool{}
	for i := leaf; i > 0; i = t[i].Parent {
		path[i] = true
	}
	return path
}

// Stage on the same candidate tree as the final reply. A failed or canceled
// save discards the body and its proposals in one operation.
func (t tree) stageRemember(source int, proposals []rememberCandidate) {
	if len(proposals) == 0 || !t.rememberEnabled() || source == 0 || source != t.leaf() ||
		!t[source].visible() || t[source].role() != "assistant" || t[source].isNarrator() || t.protectedBranch(source) {
		return
	}
	c := t[0].Remember
	for _, proposal := range proposals {
		if proposal.id == "" {
			proposal.id = rand.Text()
		}
		c.Pending = append(c.Pending, RememberProposal{ID: proposal.id, Source: source, Text: proposal.text, Keywords: proposal.keywords})
	}
	c.Revision++
}
