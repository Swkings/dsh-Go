package tavern

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
)

// Each actor's logical reply owns one loop. Only the draws are durable
// before commit. State and memory effects stay on the candidate turn.
type rollTurn struct {
	run       *modelTurn
	id        string
	staged    stateToolRuns
	proposals []rememberCandidate
}

func (p *stateTurn) bindTools(t tree, child int, normal bool) {
	var candidates []rememberCandidate
	if p.roll != nil {
		p.roll.run.bindRolls(child, p.roll.id)
		candidates = p.roll.proposals
	}
	if normal && p.remember {
		_, last := p.calls.split()
		t.stageRemember(child, append(candidates, last...))
	}
}

func (r *rollTurn) complete(ctx context.Context, channel Channel, target string, body map[string]any, messages []Message, p *stateTurn, emit func(string), usage *wireUsage) (string, error) {
	var history []any
	var text strings.Builder
	for request := 1; ; request++ {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		u := wireUsage{requested: usage.requested, startedAtMs: usage.startedAtMs}
		reply, err := channel.exchange(ctx, target, body, emit, &u, p.calls)
		if err != nil {
			return "", err
		}
		text.WriteString(reply)
		usage.include(request, u)
		if !p.calls.snapshot.seen || u.finish != "stop" && u.finish != "tool_calls" {
			return text.String(), nil
		}
		assistant, batch, err := p.calls.replay(request, reply)
		if err != nil {
			return "", err
		}
		if request == 1 {
			r.id = rand.Text()
			for _, message := range messages {
				history = append(history, message)
			}
		}
		history = append(history, assistant)
		for _, call := range batch {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			result, err := r.execute(ctx, request, call, p)
			if err != nil {
				return "", err
			}
			history = append(history, storyObject{"role": "tool", "tool_call_id": call.id, "content": string(encoded(result))})
		}
		body["messages"] = history
		p.calls = &stateToolCalls{snapshot: &rollSnapshot{priorText: text.Len() > 0}, remember: p.calls.remember, memoryOnly: p.calls.memoryOnly}
	}
}

func (r *rollTurn) execute(ctx context.Context, request int, call replayCall, p *stateTurn) (any, error) {
	raw := []byte(call.args)
	if call.name == "roll" {
		key := rollKey{TurnID: r.id, Request: request, Index: call.index, CallID: call.id}
		return r.run.toolRoll(ctx, key, raw)
	}
	receipt := storyObject{"version": 1, "executionId": rand.Text(), "tool": call.name, "status": "rejected", "committed": false, "result": nil, "error": nil}
	code := "tool_not_offered"
	switch {
	case call.name == "remember" && p.calls.remember:
		if candidate, ok := parseRememberCandidate(raw); ok {
			candidate.id = rand.Text()
			r.proposals = append(r.proposals, candidate)
			receipt["status"], receipt["committed"] = "staged", nil
			receipt["result"] = storyObject{"proposalId": candidate.id, "mode": "ask", "status": "staged"}
			return receipt, nil
		}
		code = "invalid_argument"
	case call.name == "update_state" && !p.calls.memoryOnly:
		source := fmt.Sprintf("tool:%d:%s", call.index, call.id)
		batch := parseStateTool(source, raw)
		result := r.stageState(p.session, batch)
		receipt["status"], receipt["result"] = result["status"], result
		if result["status"] == "staged" {
			receipt["committed"] = nil
		}
		return receipt, nil
	case call.name != "remember" && call.name != "update_state":
		code = "unknown_tool"
	}
	receipt["error"] = storyObject{"code": code}
	return receipt, nil
}

// Return the decision and public paths, never state values or raw operations.
func (r *rollTurn) stageState(s *stateSession, batch stateBatch) storyObject {
	start, issuesAt := len(s.Receipts), len(s.Issues)
	r.staged.stage(s, batch, true)
	accepted, rejected := 0, 0
	for _, item := range s.Receipts[start:] {
		op := item.(storyObject)
		if op["accepted"] == true {
			accepted++
		} else if skipped, ok := op["skippedCount"].(int); ok {
			rejected += skipped
		} else {
			rejected++
		}
	}
	issues := []any{}
	for _, item := range s.Issues[issuesAt:] {
		issue := item.(storyObject)
		issues = append(issues, storyObject{"code": issue["code"], "path": issue["path"]})
		if len(issues) == 32 {
			break
		}
	}
	if len(batch.issues) > 0 {
		rejected = 1
	}
	status := "staged"
	if accepted == 0 && rejected > 0 {
		status = "rejected"
	}
	return storyObject{"status": status, "acceptedCount": accepted, "rejectedCount": rejected, "issues": issues}
}
