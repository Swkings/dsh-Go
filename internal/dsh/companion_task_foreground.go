package dsh

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"
)

type foregroundOwner struct {
	store, task, execution, source, message string
	rev, item                               int64
}

type notesForeground struct {
	foregroundOwner
	ctx      context.Context
	cancel   context.CancelFunc
	snapshot object // Latest validated frame, guarded by Client.mu.
}

func (c *Client) taskForeground(ctx context.Context, op, store, id, execution string, p object) (object, error) {
	token := str(p["foregroundId"])
	origin := obj(p["origin"])
	item, ok := taskNumber(origin["itemNo"])
	rev, _ := taskNumber(p["expectedTaskRev"])
	source, message := str(origin["sourceSessionId"]), str(origin["messageId"])
	if p["kind"] != notesTask || !taskID.MatchString(token) || !taskID.MatchString(message) ||
		source == "" || strings.ContainsRune(source, 0) || utf8.RuneCountInString(source) > 256 || rev < 1 || !ok || item < 0 {
		return nil, errTaskInvalid
	}
	owner := foregroundOwner{store, id, execution, source, message, rev, item}
	c.mu.Lock()
	if c.foregrounds == nil {
		c.foregrounds = make(map[string]*notesForeground)
	}
	// Bridge calls can arrive out of order. A nil entry consumes this local
	// one-shot id even if the stop was delivered before the run.
	held, used := c.foregrounds[token]
	if op == "stopTaskForeground" {
		defer c.mu.Unlock()
		if held == nil {
			c.foregrounds[token] = nil
		} else if held.foregroundOwner != owner {
			return nil, errTaskConflict
		} else {
			held.cancel()
		}
		return object{"stopped": true}, nil
	}
	if used || obj(p["expectedArgs"]) == nil {
		c.mu.Unlock()
		return nil, errTaskConflict
	}
	for _, other := range c.foregrounds {
		if other != nil && other.store == store && other.task == id {
			c.mu.Unlock()
			return nil, errTaskConflict
		}
	}
	ctx, cancel := c.scoped(ctx)
	f := &notesForeground{foregroundOwner: owner, ctx: ctx, cancel: cancel}
	c.foregrounds[token] = f
	c.mu.Unlock()
	defer func() {
		cancel()
		c.mu.Lock()
		c.foregrounds[token] = nil
		c.mu.Unlock()
	}()

	if err := c.supportsTask(ctx, store, notesTask, true); err != nil {
		return nil, err
	}
	doc, err := c.task(ctx, store, id, execution)
	if err != nil {
		return nil, err
	}
	if !f.matches(doc, p) || doc["cancelRequested"] != false {
		return nil, errTaskConflict
	}
	switch doc["state"] {
	case "queued", "waiting", "running", "unknown":
	default:
		return nil, errTaskConflict
	}
	if deadline := obj(doc["agreement"])["deadlineAtMs"]; deadline != nil {
		at, valid := integer(deadline)
		if !valid || at <= time.Now().UnixMilli() {
			return nil, errTaskConflict
		}
	}
	return c.runForeground(f, p, doc)
}

func (f *notesForeground) matches(doc, p object) bool {
	agreement := obj(doc["agreement"])
	return doc["taskRev"] == float64(f.rev) && sameTaskCreation(doc, p) &&
		agreement["afterExit"] == "pause" && reflect.DeepEqual(agreement["args"], p["expectedArgs"])
}

func (c *Client) runForeground(f *notesForeground, p, last object) (object, error) {
	wire := object{"v": 1, "hostStoreId": f.store, "hostExecutionId": f.execution, "taskRev": f.rev, "sourceSessionId": f.source}
	// The live response is the foreground grant. It can be idle while
	// awaiting approval, so only startup has a deadline.
	client := *c.http
	client.Timeout = 0
	header := time.AfterFunc(15*time.Second, f.cancel)
	res, err := c.requestWith(f.ctx, &client, http.MethodPost, taskPath+"/"+f.task+"/foreground", wire)
	header.Stop()
	if err != nil {
		return nil, errTaskUnknown
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		raw, err := io.ReadAll(io.LimitReader(res.Body, 16385))
		if err != nil || len(raw) > 16384 {
			return nil, errTaskUnknown
		}
		return nil, taskFailure(res.StatusCode, true, raw)
	}
	if media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type")); media != "application/x-ndjson" {
		return nil, errTaskUnknown
	}
	lines := bufio.NewScanner(res.Body)
	lines.Buffer(nil, (1<<20)+1)
	received := false
	for lines.Scan() {
		raw := lines.Bytes()
		if len(raw) == 0 {
			continue
		}
		var doc object
		if len(raw) > 1<<20 || !utf8.Valid(raw) || json.Unmarshal(raw, &doc) != nil ||
			doc["v"] != 1.0 || doc["hostStoreId"] != f.store || doc["hostExecutionId"] != f.execution || !taskSnapshot(doc, f.task) {
			return nil, errTaskUnknown
		}
		if !f.matches(doc, p) || doc["cancelRequested"] != false {
			return nil, errTaskConflict
		}
		seq, _ := integer(doc["runnerReceiptSeq"])
		previous, _ := integer(last["runnerReceiptSeq"])
		if seq < previous || seq == previous && !reflect.DeepEqual(last, doc) {
			return nil, errTaskUnknown
		}
		c.mu.Lock()
		f.snapshot = doc
		c.mu.Unlock()
		last, received = doc, true
	}
	if !received || lines.Err() != nil || f.ctx.Err() != nil {
		return nil, errTaskUnknown
	}
	return last, nil
}
