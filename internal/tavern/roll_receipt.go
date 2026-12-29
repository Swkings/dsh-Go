package tavern

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	errRollUnavailable = errors.New("tavern/roll-unavailable")
	errRollConflict    = errors.New("tavern/roll-conflict")
	errRollUnresolved  = errors.New("tavern/roll-unresolved")
)

type rollReceipt struct {
	Version     int         `json:"version"`
	ExecutionID string      `json:"executionId"`
	Tool        string      `json:"tool"`
	Status      string      `json:"status"`
	Committed   *bool       `json:"committed"`
	Result      *rollResult `json:"result"`
	Error       storyObject `json:"error"`
}

// TurnID is generated locally for one logical reply. A provider may reuse a
// call ID across requests, but never for different indexes within a request.
type rollKey struct {
	TurnID, CallID string
	Request, Index int
}

type storedRoll struct {
	TurnID                 string
	Request, Index         int
	CallHash, ArgumentHash string
	Receipt                rollReceipt
}

// A failed reply must not lose a die already drawn. Keep these records
// separate from the candidate .tree, even during regeneration.
type rollLedger struct {
	Records []storedRoll
	Check   string
}

func (b *rollLedger) checksum(path string) string {
	// Bind the whole file to its shelf identity. Never redraw on a partial
	// file or if two chats' ledgers have been swapped.
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]any{filepath.Base(filepath.Dir(path)), filepath.Base(path), b.Records})))
}

func readRolls(path string) (*rollLedger, error) {
	file := path + ".rolls"
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return &rollLedger{}, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, errShelfStorage
	}
	raw, err := os.ReadFile(file)
	var b rollLedger
	if err != nil || json.Unmarshal(raw, &b) != nil || b.Check != b.checksum(path) {
		return nil, errShelfStorage
	}
	return &b, nil
}

// A missing file is only an empty history if the tree has no evidence of
// previous rolls. Never start again from an older or incomplete ledger.
func (t tree) rollLedger(path string) (*rollLedger, error) {
	b, err := readRolls(path)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, v := range b.Records {
		seen[v.TurnID] = true
		r := v.Receipt
		if r.Status == "committed" && (r.Committed == nil || !*r.Committed || r.Result == nil || r.Result.Label != nil && privacy.Sensitive(*r.Result.Label)) {
			return nil, errShelfStorage
		}
	}
	for i := range t {
		for _, turn := range t[i].RollTurns {
			if !seen[turn] {
				return nil, errShelfStorage
			}
		}
	}
	return b, nil
}

func (r rollReceipt) unresolved() rollReceipt {
	r.Status, r.Committed, r.Result = "unresolved", nil, nil
	r.Error = storyObject{"code": "result_unconfirmed"}
	return r
}

func (r rollReceipt) replay() (rollReceipt, error) {
	switch r.Status {
	case "committed", "rejected":
		return r, nil
	case "cancelled_before_execution":
		return r, context.Canceled
	default:
		// Even a crash between the draw and the final rename leaves a
		// prepared intent. There is no safe way to tell if RNG ran.
		return r.unresolved(), errRollUnresolved
	}
}

func (run *modelTurn) toolRoll(ctx context.Context, key rollKey, raw []byte) (rollReceipt, error) {
	return run.recordRoll(ctx, key, raw, secureRollInt, save)
}

// The caller checks the final request's tool offer and complete batch first.
// Serialize the intent, draw and result with chat deletion and branch writes.
func (run *modelTurn) recordRoll(ctx context.Context, key rollKey, raw []byte, next func(int) int, write func(string, []byte) error) (rollReceipt, error) {
	l := run.lib
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return rollReceipt{}, err
	}
	if !l.busy[run.id] || l.closed || !run.t[0].RollEnabled || run.t.protectedBranch(run.parent) || key.TurnID == "" || key.CallID == "" || key.Request < 1 || key.Index < 0 {
		return rollReceipt{}, errRollUnavailable
	}
	if err := run.packs.check(l); err != nil {
		return rollReceipt{}, err
	}
	path := strings.TrimSuffix(run.path, ".tree")
	b, err := run.t.rollLedger(path)
	if err != nil {
		return rollReceipt{}, err
	}
	call := fmt.Sprintf("%x", sha256.Sum256([]byte(key.CallID)))
	args := fmt.Sprintf("%x", sha256.Sum256(raw))
	for _, v := range b.Records {
		if v.TurnID != key.TurnID || v.Request != key.Request || v.Index != key.Index && v.CallHash != call {
			continue
		}
		if v.Index != key.Index || v.CallHash != call || v.ArgumentHash != args {
			return rollReceipt{}, errRollConflict
		}
		return v.Receipt.replay()
	}

	p, issue := parseToolRoll(raw)
	if p.Label != nil && privacy.Sensitive(*p.Label) {
		issue = storyObject{"code": "invalid_argument", "fieldPath": "label", "message": "The dice label contains sensitive data."}
	}
	r := rollReceipt{Version: 1, ExecutionID: rand.Text(), Tool: "roll", Status: "prepared"}
	b.Records = append(b.Records, storedRoll{key.TurnID, key.Request, key.Index, call, args, rollReceipt{}})
	persist := func() error {
		b.Records[len(b.Records)-1].Receipt = r
		b.Check = b.checksum(path)
		if write(path+".rolls", encoded(b)) != nil {
			return errShelfStorage
		}
		return nil
	}
	if issue != nil {
		r.Status, r.Committed, r.Error = "rejected", new(false), issue
		if err := persist(); err != nil {
			return rollReceipt{}, err
		}
		return r, nil
	}
	if err := persist(); err != nil {
		return rollReceipt{}, err
	}
	if ctx.Err() != nil {
		r.Status, r.Committed, r.Error = "cancelled_before_execution", new(false), storyObject{"code": "not_executed"}
	} else if result, ok := p.draw(next); ok {
		r.Status, r.Committed, r.Result = "committed", new(true), &result
	} else {
		r = r.unresolved()
	}
	if err := persist(); err != nil {
		return r.unresolved(), err
	}
	if err := ctx.Err(); err != nil {
		return r, err
	}
	return r.replay()
}

// A continuation can append a second turn to the same message. Publishing
// this association uses the reply's own tree commit, never a second write.
func (run *modelTurn) bindRolls(child int, turnID string) {
	n := &run.t[child]
	if turnID != "" && !slices.Contains(n.RollTurns, turnID) {
		n.RollTurns = append(n.RollTurns, turnID)
	}
}

// Caller holds the library lock. Only an explicitly opened manager reads
// receipts. Chat, JSONL and prompt projection need no access to this file.
func (t tree) nodeRolls(path string, child int) ([]rollReceipt, error) {
	if !t[0].RollEnabled || t.protectedBranch(t.leaf()) {
		return nil, nil
	}
	rows, err := t.branchRolls(path)
	return rows[child], err
}

func (t tree) branchRolls(path string) (map[int][]rollReceipt, error) {
	source := map[string]int{}
	for i := t[0].Next; i != 0; i = t[i].Next {
		n := t[i]
		if !n.visible() || n.role() != "assistant" || n.isNarrator() {
			continue
		}
		for _, turn := range n.RollTurns {
			source[turn] = i
		}
	}
	if len(source) == 0 {
		return nil, nil
	}
	b, err := t.rollLedger(path)
	if err != nil {
		return nil, err
	}
	rows := map[int][]rollReceipt{}
	for _, v := range b.Records {
		if child := source[v.TurnID]; child > 0 {
			rows[child] = append(rows[child], v.Receipt)
		}
	}
	return rows, nil
}
