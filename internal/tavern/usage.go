package tavern

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"time"
)

type ReportedUsage struct {
	Model            string `json:"model"`
	StartedAtMs      int64  `json:"startedAtMs"`
	PromptTokens     int64  `json:"promptTokens"`
	CacheHitTokens   int64  `json:"cacheHitTokens"`
	CompletionTokens int64  `json:"completionTokens"`
}

type PathUsage struct {
	Model            string `json:"model"`
	UTCWeekday       int    `json:"utcWeekday"`
	UTCHour          int    `json:"utcHour"`
	PromptTokens     int64  `json:"promptTokens"`
	CacheHitTokens   int64  `json:"cacheHitTokens"`
	CompletionTokens int64  `json:"completionTokens"`
	ReplyCount       int64  `json:"replyCount"`
}

// Before schema 5, only a matching version-1 inspection owns a report.
// The separate "usage" column can contain estimates and is never a source.
func legacyUsage(version int, chatID, nodeID string, at int64, own json.RawMessage, reported string) *ReportedUsage {
	raw := json.RawMessage(reported)
	if version < 5 {
		var extra struct {
			Inspection struct {
				Version        float64
				ChatID, NodeID string
				ReportedUsage  json.RawMessage
			}
		}
		if json.Unmarshal(own, &extra) != nil {
			return nil
		}
		i := extra.Inspection
		if i.Version != 1 || i.ChatID != chatID || i.NodeID != nodeID {
			return nil
		}
		raw = i.ReportedUsage
	}
	if len(raw) == 0 {
		return nil
	}
	var report struct {
		Model                                                       string
		StartedAtMs, PromptTokens, CacheHitTokens, CompletionTokens *int64
	}
	if json.Unmarshal(raw, &report) != nil || report.PromptTokens == nil || report.CacheHitTokens == nil || report.CompletionTokens == nil {
		return nil
	}
	if version >= 5 && report.StartedAtMs != nil {
		at = *report.StartedAtMs
	}
	return &ReportedUsage{
		Model: report.Model, StartedAtMs: at, PromptTokens: *report.PromptTokens,
		CacheHitTokens: *report.CacheHitTokens, CompletionTokens: *report.CompletionTokens,
	}
}

// A continuation replaces its target. While the request is in flight the
// old report stays on disk for rollback but is not a completed reply.
func (run *modelTurn) excludeContinuationUsage(target int) func() {
	l := run.lib
	l.mu.Lock()
	if l.continuing == nil {
		l.continuing = make(map[string]int)
	}
	l.continuing[run.path] = target
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		delete(l.continuing, run.path)
		l.mu.Unlock()
	}
}

type usageBucket struct {
	model         string
	weekday, hour int
}

// Read only the selected path's counters. Parents precede children on disk,
// so we can skip message bodies and stop as soon as the selected leaf is seen.
func (l *Library) PathUsage(cardID, id string) ([]PathUsage, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path + ".tree")
	if errors.Is(err, os.ErrNotExist) {
		// A raw ST import without a native tree has no provider reports.
		info, err := os.Stat(path + ".jsonl")
		if errors.Is(err, os.ErrNotExist) {
			return nil, errChatMissing
		}
		if err != nil || !info.Mode().IsRegular() {
			return nil, errShelfStorage
		}
		return []PathUsage{}, nil
	}
	if err != nil {
		return nil, errShelfStorage
	}
	defer file.Close()
	d := json.NewDecoder(file)
	if token, err := d.Token(); err != nil || token != json.Delim('[') {
		return nil, errNode
	}
	exclude := l.continuing[path+".tree"]
	buckets := map[usageBucket]int{}
	out := []PathUsage{}
	parent, next := 0, 0
	for i := 0; ; i++ {
		var n struct {
			Parent, Next              int
			Deleted, System, Narrator bool
			Row                       *struct {
				User bool `json:"is_user"`
			}
			Usage *ReportedUsage
		}
		if !d.More() || d.Decode(&n) != nil {
			return nil, errNode
		}
		if i != next {
			continue
		}
		if n.Deleted || n.Row == nil || n.Parent != parent || n.Next != 0 && n.Next <= i {
			return nil, errNode
		}
		// ST's hidden flag suppresses the message in prompts, not its usage.
		if u := n.Usage; i > 0 && i != exclude && u != nil && !n.Row.User && !n.System && !n.Narrator {
			at := time.UnixMilli(u.StartedAtMs).UTC()
			key := usageBucket{u.Model, (int(at.Weekday())+6)%7 + 1, at.Hour()}
			index, ok := buckets[key]
			if !ok {
				index = len(out)
				buckets[key] = index
				out = append(out, PathUsage{Model: key.model, UTCWeekday: key.weekday, UTCHour: key.hour})
			}
			total := &out[index]
			total.PromptTokens += u.PromptTokens
			total.CacheHitTokens += u.CacheHitTokens
			total.CompletionTokens += u.CompletionTokens
			total.ReplyCount++
		}
		if n.Next == 0 {
			break
		}
		parent, next = i, n.Next
	}
	slices.SortFunc(out, func(a, b PathUsage) int {
		return cmp.Or(cmp.Compare(a.Model, b.Model), cmp.Compare(a.UTCWeekday, b.UTCWeekday), cmp.Compare(a.UTCHour, b.UTCHour))
	})
	return out, nil
}
