package dsh

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
)

// Ordinary forks have no parentSessionId. A legacy preference can name a
// candidate, but only the Host's workspace membership and inherited log can
// establish that it is a version of this exact prompt.
type ReplyVerifier struct {
	client    *Client
	locations map[string]replyLocation
	history   map[string]replyProof
}

type replyLocation struct {
	cwd, workspace string
}

func (c *Client) ReplyVerifier(ctx context.Context) (*ReplyVerifier, error) {
	rows, err := c.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	v := &ReplyVerifier{c, make(map[string]replyLocation), make(map[string]replyProof)}
	for _, row := range rows {
		if row.Cwd != "" && row.ParentSessionID == "" && row.Origin != "subagent" && row.Origin != "side" {
			v.locations[row.SessionID] = replyLocation{cwd: row.Cwd}
		}
	}
	done := errors.New("workspace baseline received")
	err = c.stream(ctx, "workspace/follow", nil, nil, "", func(d delivery) error {
		frame := obj(d.item)
		workspaces, ok := obj(frame["value"])["items"].([]any)
		if !ok || (frame["type"] != "baseline" && frame["type"] != "replace") {
			return errProtocol
		}
		for _, raw := range workspaces {
			row := obj(raw)
			id := str(row["workspaceId"])
			members, ok := row["sessionIds"].([]any)
			if id == "" || !ok {
				return errProtocol
			}
			for _, item := range members {
				session := str(item)
				if session == "" {
					return errProtocol
				}
				loc, known := v.locations[session]
				if known {
					if loc.workspace != "" {
						return errProtocol
					}
					loc.workspace = id
					v.locations[session] = loc
				}
			}
		}
		return done
	})
	if err == nil {
		return nil, errProtocol
	}
	if err != done {
		return nil, err
	}
	return v, nil
}

// Match returns the first personal prompt in the child, or nil if the
// inherited branch is verified but the user has not sent the edit yet.
// The Host can leave both sessions outside any workspace. In that case
// the shared cwd and full inherited prefix still have to match.
func (v *ReplyVerifier) Match(ctx context.Context, parent string, seq int64, child string) (*int64, bool, error) {
	if loc, ok := v.locations[parent]; !ok || loc != v.locations[child] || parent == child {
		return nil, false, nil
	}
	source, err := v.proof(ctx, parent)
	if err != nil {
		return nil, false, err
	}
	cut, ok := source.cuts[seq]
	if !ok {
		return nil, false, nil
	}
	fork, err := v.proof(ctx, child)
	return fork.first, err == nil && cut == fork.inherited, err
}

type replyProof struct {
	cuts      map[int64][sha256.Size]byte
	inherited [sha256.Size]byte
	first     *int64
}

func (v *ReplyVerifier) proof(ctx context.Context, id string) (replyProof, error) {
	if proof, ok := v.history[id]; ok {
		return proof, nil
	}
	c := v.client
	value, err := c.Call(ctx, "session/page", object{"request": object{
		"address": object{"kind": "session", "sessionId": id}, "maxMessages": 500,
	}})
	if err != nil {
		return replyProof{}, err
	}
	page := obj(value)
	if err := c.fillSnapshot(ctx, id, -1, page); err != nil {
		return replyProof{}, err
	}
	cursor, _ := integer(page["cursor"])
	proof, err := proveReplyHistory(list(page["records"]), cursor)
	if err == nil {
		v.history[id] = proof
	}
	return proof, err
}

func proveReplyHistory(records []any, cursor int64) (replyProof, error) {
	if cursor != int64(len(records))-1 {
		return replyProof{}, errGap
	}
	cuts := make(map[int64]int64)
	for i, raw := range records {
		event := obj(obj(raw)["event"])
		seq, ok := integer(event["seq"])
		if !ok || seq != int64(i) {
			return replyProof{}, errGap
		}
		if ownForkPrompt(event) {
			if cut, err := promptCut(records[:i+1], seq); err == nil {
				cuts[cut] = seq
			}
		}
	}
	// Hash the full copied prefix, including original event times and source
	// receipts. Keep only fingerprints at potential cuts for this one check.
	proof := replyProof{cuts: make(map[int64][sha256.Size]byte)}
	h := sha256.New()
	encode := json.NewEncoder(h)
	for i, raw := range records {
		event := obj(obj(raw)["event"])
		if forkBoundary(event) {
			proof.inherited = [sha256.Size]byte(h.Sum(nil))
		}
		if err := encode.Encode(event); err != nil {
			return replyProof{}, err
		}
		if seq, ok := cuts[int64(i)]; ok {
			proof.cuts[seq] = [sha256.Size]byte(h.Sum(nil))
		}
	}
	proof.first, _ = forkPromptTail(records, cursor)
	return proof, nil
}
