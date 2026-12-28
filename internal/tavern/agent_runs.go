package tavern

import (
	"cmp"
	"slices"
	"time"
)

// The per-chat tree is the transaction boundary. Keep only facts about
// the operation, never provider arguments, hidden state or generated text.
type AgentRun struct {
	Kind      string `json:"kind"`
	At        int64  `json:"at"`
	Node      int    `json:"node"`
	Current   bool   `json:"current"`
	Committed bool   `json:"committed"`
	Changes   int    `json:"changes"`
	Issues    int    `json:"issues"`
	Effects   int    `json:"effects"`
	Accepted  int    `json:"accepted"`
	Rejected  int    `json:"rejected"`
}

func summarizeRun(kind string, at int64, node int, result storyObject) AgentRun {
	switch kind {
	case "state.user", "state.tool", "state.tool_batch", "state.rules", "state.terminal",
		"director.success", "director.tick", "director.failure", "director.secret_failure",
		"director.event", "director.event_apply", "story.rules", "director.secret_proposal", "director.secret_bind":
	default:
		kind = "other"
	}
	changes, _ := result["changes"].([]any)
	issues, _ := result["issues"].([]any)
	effects, _ := result["effects"].([]any)
	r := AgentRun{Kind: kind, At: at, Node: node, Committed: result["committed"] != false,
		Changes: len(changes), Issues: len(issues), Effects: len(effects)}
	if _, ok := result["path"].(string); kind == "state.user" && ok && result["changes"] == nil {
		r.Changes = 1
	}
	receipts, _ := result["receipts"].([]any)
	for _, v := range receipts {
		item, _ := v.(storyObject)
		switch item["accepted"] {
		case true:
			r.Accepted++
		case false:
			r.Rejected++
		}
	}
	return r
}

func (t tree) recordRun(kind string, node int, result storyObject) {
	t[0].Runs = append(t[0].Runs, summarizeRun(kind, time.Now().UnixMilli(), node, result))
}

func (l *Library) AgentRuns(cardID, id string) ([]AgentRun, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	t, err := readTree(path)
	if err != nil {
		return nil, errShelfStorage
	}
	current := make([]bool, len(t))
	for i := t[0].Next; i != 0; i = t[i].Next {
		current[i] = true
	}
	// A planner publishes independently of the foreground turn. Merge
	// the two committed histories only on read, never rewrite its tree.
	director, err := readDirector(path)
	if err != nil {
		return nil, err
	}
	runs := append(t[0].Runs, director.Runs...)
	slices.Reverse(runs)
	slices.SortStableFunc(runs, func(a, b AgentRun) int { return cmp.Compare(b.At, a.At) })
	runs = runs[:min(len(runs), 100)]
	for i := range runs {
		r := &runs[i]
		if r.Node < 1 || r.Node >= len(t) || t[r.Node].Deleted {
			r.Node = 0
		}
		r.Current = current[r.Node]
	}
	return append([]AgentRun{}, runs...), nil
}
