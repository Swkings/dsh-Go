package dsh

import (
	"cmp"
	"context"
	"errors"
	"strings"
)

type Event struct {
	Pulse            *runPulse         `json:"pulse,omitempty"`
	Compacting       bool              `json:"compacting,omitempty"`
	Marks            []TurnMark        `json:"marks,omitempty"`
	Turns            []TurnBoundary    `json:"turns,omitempty"`
	ArtifactBase     string            `json:"-"`
	Artifacts        []TurnArtifacts   `json:"artifacts,omitempty"`
	ToolActive       bool              `json:"toolActive,omitempty"`
	TurnEnd          string            `json:"turnEnd,omitempty"`
	Todos            []TodoItem        `json:"todos,omitempty"`
	Usage            map[string]int64  `json:"usage,omitempty"`
	OwnForkPrompt    *int64            `json:"-"`
	Timeline         map[string]any    `json:"timeline,omitempty"`
	TimelineEditable bool              `json:"timelineEditable,omitempty"`
	Scope            string            `json:"scope,omitempty"`
	Pending          map[string]string `json:"pending,omitempty"`
	Continuation     *int64            `json:"continuation,omitempty"`
	Subagent         bool              `json:"subagent,omitempty"`
	Cursor           int64             `json:"cursor"`
	Type             string            `json:"type"`
	SessionID        string            `json:"sessionId"`
	BeforeSeq        int64             `json:"beforeSeq"`
	HasMore          bool              `json:"hasMore"`
	Messages         []Message         `json:"messages,omitempty"`
	Message          *Message          `json:"message,omitempty"`
	EventID          string            `json:"eventId,omitempty"`
	CallID           string            `json:"callId,omitempty"`
	ToolName         string            `json:"toolName,omitempty"`
	Reason           string            `json:"reason,omitempty"`
	DisplayReason    map[string]string `json:"displayReason,omitempty"`
	Approval         *ApprovalDetail   `json:"approval,omitempty"`
	Purpose          string            `json:"purpose,omitempty"`
	Questions        []any             `json:"questions,omitempty"`
	Running          bool              `json:"running"`
	Text             string            `json:"text,omitempty"`
}

type Message struct {
	FinalAnswer bool           `json:"finalAnswer,omitempty"`
	Role        string         `json:"role"`
	CommandID   string         `json:"commandId,omitempty"`
	CommandKind string         `json:"commandKind,omitempty"`
	Time        int64          `json:"time,omitempty"`
	ToolCallID  string         `json:"toolCallId,omitempty"`
	ToolStart   bool           `json:"toolStart,omitempty"`
	ToolFailed  bool           `json:"toolFailed,omitempty"`
	ToolView    map[string]any `json:"toolView,omitempty"`
	FileChange  *FileChange    `json:"fileChange,omitempty"`
	Text        string         `json:"text"`
	Attachments []Attachment   `json:"attachments,omitempty"`
	Reasoning   string         `json:"reasoning,omitempty"`
	RequestID   string         `json:"requestId,omitempty"`
	Seq         int64          `json:"seq"`
	ForkSeq     *int64         `json:"forkSeq,omitempty"`
}

func durableMessage(e object, seq int64) *Message {
	data := obj(e["data"])
	at, _ := integer(e["time"])
	m := &Message{Seq: seq, Time: at}
	var parts []any
	switch e["type"] {
	case "command/run", "command/done":
		m.Role = "command"
		m.CommandID = str(data["commandId"])
		if m.CommandID == "" {
			return nil
		}
		if e["type"] == "command/run" {
			name := str(data["name"])
			if name == "" {
				return nil
			}
			m.Text = "/" + name
			if name != "feedback" {
				m.Text += str(data["args"])
			}
		} else {
			m.CommandKind = str(data["kind"])
			if m.CommandKind != "success" && m.CommandKind != "error" {
				return nil
			}
			m.Text = str(data["text"])
		}
		// Even a successful command without text settles a running row.
		return m
	case "user/message":
		source := obj(data["source"])
		// Skills, reminders and other injected context also use user/message.
		if source["kind"] != "user" {
			return nil
		}
		m.Role = "user"
		m.RequestID = str(source["rpcId"])
		parts = list(data["content"])
	case "assistant/message":
		m.Role = "assistant"
		msg := obj(data["message"])
		parts = list(msg["content"])
		m.FinalAnswer = explicitAnswer(msg, parts)
	case "tool/call":
		m.Role = "tool"
		m.Text = str(data["name"])
		m.ToolStart = true
		m.ToolCallID = str(data["callId"])
	case "tool/result":
		m.Role = "tool"
		msg := obj(data["message"])
		m.ToolCallID = toolCallID(msg)
		m.ToolFailed = msg["isError"] == true
		parts = list(msg["content"])
		if problem := obj(data["error"]); problem != nil {
			m.ToolFailed = true
			m.Text = cmp.Or(str(problem["reason"]), str(problem["code"]), str(problem["name"]))
		}
	case "turn/end":
		reason := obj(data["reason"])
		if reason["kind"] != "error" {
			return nil
		}
		problem := obj(reason["error"])
		m.Role = "system"
		m.Text = cmp.Or(str(problem["message"]), str(problem["code"]), "turn/error")
	default:
		return nil
	}
	for _, raw := range parts {
		part := obj(raw)
		switch part["type"] {
		case "text":
			m.Text += str(part["text"])
		case "reasoning":
			m.Reasoning += str(part["text"])
		case "file", "image":
			m.Attachments = append(m.Attachments, attachmentPart(part))
		}
	}
	if m.Text == "" && m.Reasoning == "" && len(m.Attachments) == 0 {
		return nil
	}
	return m
}

var errGap = errors.New("dsh/follow-discontinuity")

type transcript struct {
	compacting      bool
	marks           []TurnMark
	awaitForkPrompt bool
	emit            func(Event)
	opened          bool
	seq, revision   int64
	draft           draft
	fork            forkCandidate
	approvals       approvalTrace
	files           fileTrace
	artifacts       artifactTrace
	todos           todoProjection
	turnRunning     bool
	subagent        bool
}

func (t *transcript) apply(d delivery) error {
	if d.host != nil {
		event := *d.host
		// A running edge can precede turn/start. Hide the previous list
		// until the ordered log catches up, but keep it on a stop edge.
		if event.Type == "status" && (!event.Running || t.turnRunning) {
			event.Todos = t.todos.items
		}
		t.approvals.host(event, t.emit)
		return nil
	}
	item := obj(d.item)
	if !t.opened {
		if item["type"] != "snapshot" {
			return errGap
		}
		return t.snapshot(item)
	}
	switch item["type"] {
	case "snapshot":
		return errGap
	case "event":
		e := obj(item["event"])
		seq, ok := integer(e["seq"])
		if !ok {
			return errProtocol
		}
		if seq <= t.seq {
			return nil
		}
		if seq != t.seq+1 {
			return errGap
		}
		t.seq = seq
		if t.compact(str(e["type"])) {
			t.emit(Event{Type: "pulse", Compacting: t.compacting})
		}
		t.marks = turnMark(t.marks, e, seq)
		if t.approvals.observe(e, seq) {
			t.approvals.refresh(t.emit)
			if e["type"] == "turn/end" {
				// A missing owner must not be filled from the next turn.
				clear(t.approvals.pending)
			}
		}
		m, artifacts := t.project(e, seq)
		var finished *Message
		if !t.subagent {
			finished = t.fork.observe(e, seq, m)
		}
		t.todos.observe(e, seq)
		switch e["type"] {
		case "todo/write":
			t.emit(Event{Type: "todos", Todos: t.todos.items})
		case "agent/inbox/spliced":
			t.emit(Event{Type: "inbox"})
		case "turn/start", "turn/end":
			t.turnRunning = e["type"] == "turn/start"
			var outcome string
			if !t.turnRunning {
				switch obj(obj(e["data"])["reason"])["kind"] {
				case "completed", "max-tokens":
					outcome = "done"
				case "error", "blocked":
					outcome = "failed"
				case "aborted", "interrupted":
					outcome = "stopped"
				}
			}
			t.emit(Event{
				Type: "status", Todos: t.todos.items, Running: t.turnRunning, TurnEnd: outcome, Message: finished,
				Artifacts: artifacts, Turns: []TurnBoundary{boundary(e, seq)}, Marks: t.marks,
			})
			t.marks = nil
		}
		var own *int64
		if forkBoundary(e) {
			t.awaitForkPrompt = !t.subagent
		} else if t.awaitForkPrompt && ownForkPrompt(e) {
			own, t.awaitForkPrompt = &seq, false
		}
		if m != nil {
			t.emit(Event{Type: "append", Message: m, OwnForkPrompt: own, ToolActive: len(t.approvals.calls) > 0})
		} else if e["type"] == "llm/retry" || e["type"] == "tool/result" || e["type"] == "tool/call" {
			// Tool results without displayable content still settle a running call.
			event := Event{Type: "activity", ToolActive: len(t.approvals.calls) > 0}
			if e["type"] == "llm/retry" {
				event.Pulse = &runPulse{Kind: "retry"}
			}
			t.emit(event)
		} else if own != nil {
			t.emit(Event{Type: "fork-prompt", OwnForkPrompt: own})
		}
	case "assistant-stream":
		return t.chunk(obj(item["frame"]))
	}
	return nil
}

type Page struct {
	Marks     []TurnMark      `json:"marks,omitempty"`
	Turns     []TurnBoundary  `json:"turns,omitempty"`
	Artifacts []TurnArtifacts `json:"artifacts,omitempty"`
	Messages  []Message       `json:"messages"`
	BeforeSeq int64           `json:"beforeSeq"`
	HasMore   bool            `json:"hasMore"`
}

func (c *Client) History(ctx context.Context, id string, beforeSeq int64) (Page, error) {
	return c.HistoryIn(ctx, id, beforeSeq, "")
}

func (c *Client) HistoryIn(ctx context.Context, id string, beforeSeq int64, cwd string) (Page, error) {
	raw, err := c.Call(ctx, "session/page", object{"request": object{
		"address": c.address(id), "beforeSeq": beforeSeq, "throughSeq": beforeSeq,
		"maxMessages": 500, "turnWindow": object{"minMessages": 50, "minTurns": 2},
	}})
	if err != nil {
		return Page{}, err
	}
	state := transcript{subagent: c.route(id).parent != ""}
	state.artifacts.cwd = cwd
	page, _, err := state.readPage(obj(raw), beforeSeq-1)
	return page, err
}

func (t *transcript) readPage(item object, through int64) (Page, bool, error) {
	records, ok := item["records"].([]any)
	if !ok {
		return Page{}, false, errProtocol
	}
	page := Page{Messages: []Message{}, HasMore: item["hasMore"] == true}
	// session/page has no header. Resolve historical relative paths against
	// the same base as the follow snapshot.
	if header := obj(item["header"]); header != nil {
		t.artifacts.cwd = str(header["cwd"])
	}
	var running bool
	for i, record := range records {
		e := obj(obj(record)["event"])
		seq, ok := integer(e["seq"])
		if !ok || seq > through {
			return Page{}, false, errProtocol
		}
		if i == 0 {
			page.BeforeSeq = seq
		}
		page.Marks = turnMark(page.Marks, e, seq)
		if t.emit != nil {
			t.compact(str(e["type"]))
			t.approvals.observe(e, seq)
			t.todos.observe(e, seq)
		}
		if e["type"] == "turn/start" || e["type"] == "turn/end" {
			running = e["type"] == "turn/start"
			page.Turns = append(page.Turns, boundary(e, seq))
		}
		m, artifacts := t.project(e, seq)
		page.Artifacts = append(page.Artifacts, artifacts...)
		if !t.subagent {
			if finished := t.fork.observe(e, seq, m); finished != nil {
				for j := len(page.Messages) - 1; j >= 0; j-- {
					if page.Messages[j].Seq == finished.Seq {
						page.Messages[j].ForkSeq = finished.ForkSeq
						break
					}
				}
			}
		}
		if m != nil {
			page.Messages = append(page.Messages, *m)
		}
	}
	return page, running, nil
}

func (t *transcript) snapshot(item object) error {
	cursor, ok := integer(item["cursor"])
	if !ok {
		return errProtocol
	}
	stream := obj(item["assistantStream"])
	t.revision, _ = integer(stream["revision"])
	t.seq = cursor
	t.todos.seed(obj(item["projections"]))
	page, running, err := t.readPage(item, cursor)
	if err != nil {
		return err
	}
	active := obj(stream["activeAttempt"])
	t.opened = true
	t.turnRunning = running || active != nil
	var own *int64
	if !t.subagent {
		own, t.awaitForkPrompt = forkPromptTail(list(item["records"]), cursor)
	}
	t.emit(Event{
		Compacting: t.compacting,
		Type:       "snapshot", Subagent: t.subagent, Cursor: cursor, Todos: t.todos.items, ArtifactBase: t.artifacts.cwd,
		Messages: page.Messages, Artifacts: page.Artifacts, Turns: page.Turns, Marks: page.Marks, BeforeSeq: page.BeforeSeq, HasMore: page.HasMore,
		Running: t.turnRunning, OwnForkPrompt: own, ToolActive: len(t.approvals.calls) > 0,
	})
	t.approvals.refresh(t.emit)
	if active != nil {
		t.draft.partial = true
		t.draft.id = str(active["attemptId"])
		for _, raw := range list(active["stream"]) {
			record := obj(raw)
			switch record["type"] {
			case "chunk":
				t.draft.add(obj(record["chunk"]))
			case "text-chunks", "reasoning-chunks":
				for _, v := range list(record["texts"]) {
					if record["type"] == "text-chunks" {
						t.draft.text.WriteString(str(v))
					} else {
						t.draft.reasoning.WriteString(str(v))
					}
				}
			}
		}
		t.emit(t.draft.event())
	}
	return nil
}

type draft struct {
	units           int64
	partial         bool
	id              string
	text, reasoning strings.Builder
}

func (d *draft) event() Event {
	return Event{Type: "draft", Message: &Message{Role: "assistant", Seq: -1, Text: d.text.String(), Reasoning: d.reasoning.String()}}
}

func (d *draft) add(chunk object) bool {
	switch chunk["type"] {
	case "text-delta":
		d.text.WriteString(str(chunk["text"]))
	case "reasoning-delta":
		d.reasoning.WriteString(str(chunk["text"]))
	default:
		return false
	}
	return true
}

func (t *transcript) chunk(frame object) error {
	revision, ok := integer(frame["revision"])
	if !ok || t.revision+1 != revision {
		return errGap
	}
	t.revision = revision
	attempt := str(frame["attemptId"])
	switch frame["type"] {
	case "start":
		t.draft = draft{id: attempt}
	case "chunk":
		if attempt != t.draft.id {
			return errGap
		}
		chunk := obj(frame["chunk"])
		pulse := t.draft.pulse(chunk)
		if t.draft.add(chunk) {
			event := t.draft.event()
			event.Pulse = pulse
			t.emit(event)
		} else if pulse != nil {
			t.emit(Event{Type: "pulse", Pulse: pulse})
		}
	case "end":
		if attempt != t.draft.id {
			return errGap
		}
		t.draft = draft{}
		if obj(frame["outcome"])["kind"] != "committed" || obj(frame["outcome"])["eventType"] != "assistant/message" {
			t.emit(t.draft.event())
		}
	}
	return nil
}
