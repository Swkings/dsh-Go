package host

import (
	"crypto/sha256"
	"path/filepath"
	"strings"
	"sync"
)

// One in-flight draft per attachment. Upload handles, task IDs and paging
// cursors must not follow a session key into another attachment.
type agentAttachment struct {
	key, instance  string
	mu             sync.Mutex
	fileScope, dir string
	id             string
	files          []agentUpload
	sent           bool
	input          [sha256.Size]byte
	placement      string

	// The reader must never wait on mu, which a file upload holds across RPC.
	taskMu        sync.Mutex
	taskScope     string
	tasks, agents map[string]*taskTarget
	calls         map[string]string
	history       bool
	serial        int
}

func (ch *Channel) attachSession(view fields) {
	key, _ := view["key"].(string)
	instance, _ := view["instanceId"].(string)
	fileScope, _ := view["fileScope"].(string)
	taskScope, _ := view["taskScope"].(string)
	cwd, _ := view["cwd"].(string)
	caps, _ := view["capabilities"].(fields)
	s := &agentAttachment{key: key, instance: instance}
	local := ch.local && ch.tunnel == nil && key != "" && instance != ""
	if local && caps["fileUploads"] == float64(1) && fileScope != "" && filepath.IsAbs(cwd) && !strings.ContainsAny(cwd, "\r\n\x00") {
		s.fileScope, s.dir = fileScope, filepath.Join(cwd, ".dsh-go", "uploads")
	} else {
		delete(view, "fileScope")
	}
	if local && caps["scopedTasks"] == float64(1) && taskScope != "" {
		s.taskScope = taskScope
		if caps["tasks"] == true {
			s.tasks = make(map[string]*taskTarget)
		}
		if caps["subagents"] == true {
			s.agents = make(map[string]*taskTarget)
			s.calls = make(map[string]string)
			s.history = caps["subagentHistory"] == true
		}
		s.observe(view)
	} else {
		delete(view, "taskScope")
	}
	if s.fileScope != "" || s.taskScope != "" {
		ch.attachments.Store(key, s)
	} else {
		ch.attachments.Delete(key)
	}
}

type taskTarget struct {
	serial                     int
	call                       string
	foreground, live, stopping bool
	page, requested            int
	before                     fields
}

func (s *agentAttachment) observe(frame fields) {
	if s.taskScope == "" || frame["instanceId"] != s.instance {
		return
	}
	events, _ := frame["events"].([]any)
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	for _, raw := range events {
		e, _ := raw.(fields)
		agent, _ := e["agentId"].(string)
		switch e["type"] {
		case "subagent.start":
			if agent != "" && s.agents != nil {
				// Claude can replace a call ID with the real agent ID on
				// a second start. The old target no longer names this lane.
				call, _ := e["parentCallId"].(string)
				if previous := s.agents[agent]; previous != nil {
					if call == "" {
						call = previous.call
					}
					delete(s.calls, previous.call)
				}
				if call == "" {
					call = agent
				}
				delete(s.agents, s.calls[call])
				child := s.started(e)
				child.call = call
				s.calls[call], s.agents[agent] = agent, child
			}
		case "subagent.end":
			if child := s.agents[agent]; child != nil {
				child.live = false
			}
		default:
			if e["parentCallId"] != nil || s.tasks == nil {
				continue
			}
			task, _ := e["taskId"].(string)
			target := s.tasks[task]
			switch e["type"] {
			case "task.start":
				delete(s.tasks, task)
				if task != "" && e["hidden"] != true {
					target = s.started(e)
					target.foreground = e["background"] == false
					s.tasks[task] = target
				}
			case "task.update":
				if target != nil {
					patch, _ := e["patch"].(fields)
					if status, ok := patch["status"].(string); ok {
						target.live = status == "running" || status == "pending"
					}
					if background, ok := patch["background"].(bool); ok {
						target.foreground = !background
					}
				}
			case "task.end":
				if target != nil {
					target.live = false
				}
			case "tasks.snapshot":
				ids, _ := e["taskIds"].([]any)
				live := make(map[string]bool, len(ids))
				for _, v := range ids {
					id, _ := v.(string)
					live[id] = true
				}
				for id, item := range s.tasks {
					if !live[id] {
						item.live = false
					}
				}
			}
		}
	}
}

func (s *agentAttachment) started(event fields) *taskTarget {
	s.serial++
	event["taskRevision"] = s.serial
	return &taskTarget{serial: s.serial, live: true}
}
