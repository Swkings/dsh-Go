package host

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	errTaskStale   = errors.New("agent-task/stale")
	errTaskFailed  = errors.New("agent-task/failed")
	errStopUnknown = errors.New("agent-task/stop-unknown")
)

func (ch *Channel) agentTask(ctx context.Context, op string, args fields) (fields, error) {
	key, _ := args["key"].(string)
	raw, ok := ch.attachments.Load(key)
	if !ok || !ch.local || ch.tunnel != nil || !ch.Alive() {
		return nil, errTaskStale
	}
	s := raw.(*agentAttachment)
	if s.taskScope == "" || s.taskScope != args["taskScope"] || s.instance != args["instanceId"] {
		return nil, errTaskStale
	}
	cmd := fields{"key": key, "expectedInstanceId": s.instance, "taskScope": s.taskScope}
	group, arg := s.tasks, "taskId"
	if strings.HasPrefix(op, "subagent-") {
		group, arg = s.agents, "agentId"
	}
	id, _ := args[arg].(string)
	cmd[arg] = id
	stop := op == "task-stop" || op == "subagent-stop"
	s.taskMu.Lock()
	item := group[id]
	if item == nil || item.foreground || fileNumber(args["taskRevision"]) != item.serial || (stop && (!item.live || item.stopping)) {
		s.taskMu.Unlock()
		return nil, errTaskStale
	}
	if op == "subagent-history" {
		if !s.history || (args["before"] != nil && (item.before == nil || fileNumber(args["before"]) != item.page)) {
			s.taskMu.Unlock()
			return nil, errTaskStale
		}
		if args["before"] != nil {
			cmd["window"] = item.before
		}
		item.requested++
	}
	page := item.requested
	if stop {
		item.stopping = true
	}
	s.taskMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	answer, err := ch.request(ctx, op, cmd)
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	current, _ := ch.attachments.Load(key)
	if current != s || group[id] != item || item.foreground || (op == "subagent-history" && item.requested != page) {
		return nil, errTaskStale
	}
	if err != nil {
		switch err.Error() {
		case "not-live", "attachment-cancelled":
			return nil, errTaskStale
		case "subagent-history-too-large":
			return nil, errors.New("agent-task/history-too-large")
		}
		if stop {
			return nil, errStopUnknown
		}
		return nil, errTaskFailed
	}
	if stop {
		stopped, ok := answer["stopped"].(bool)
		// A missing acknowledgement is not permission to issue a second stop.
		if !ok {
			return nil, errStopUnknown
		}
		item.stopping = stopped
		return fields{"stopped": stopped}, nil
	}
	if op == "task-output" {
		text, ok := answer["text"].(string)
		if !ok && answer["text"] != nil {
			return nil, errTaskFailed
		}
		return fields{"text": text}, nil
	}
	events, ok := answer["events"].([]any)
	if !ok {
		return nil, errTaskFailed
	}
	result := fields{"events": events}
	if answer["hasOlder"] == true {
		// Keep the backend cursor on this connection, never take one from the UI.
		skip := fileNumber(answer["skippedFromStart"])
		cursor, _ := answer["sourceCursor"].(string)
		if skip < 0 && cursor != "" {
			skip = 0
		}
		if skip < 0 || (skip == 0 && cursor == "") {
			return nil, errTaskFailed
		}
		item.before = fields{"count": 400, "skipFromStart": skip}
		if cursor != "" {
			item.before["sourceCursor"] = cursor
		}
		item.page = page
		result["nextPage"] = page
	} else {
		item.before = nil
	}
	return result, nil
}
