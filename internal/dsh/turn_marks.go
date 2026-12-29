package dsh

import (
	"crypto/sha256"
	"encoding/hex"
)

// History pages split anywhere, including between approval and dispatch.
// Project only timing, counts and join keys, never arguments or stream chunks.
type TurnMark struct {
	Seq      int64      `json:"seq"`
	Time     int64      `json:"time"`
	Kind     string     `json:"kind"`
	Step     int64      `json:"step,omitempty"`
	First    int64      `json:"first,omitempty"`
	Usage    *StepUsage `json:"usage,omitempty"`
	Call     string     `json:"call,omitempty"`
	Approval string     `json:"approval,omitempty"`
	Question bool       `json:"question,omitempty"`
	Failed   bool       `json:"failed,omitempty"`
}

type StepUsage struct {
	Input     int64 `json:"input"`
	Read      int64 `json:"read"`
	Write     int64 `json:"write"`
	Output    int64 `json:"output"`
	Reasoning int64 `json:"reasoning"`
}

func linkMark(id string) string {
	if id == "" {
		return ""
	}
	key := sha256.Sum256([]byte(id))
	return hex.EncodeToString(key[:16])
}

func firstOutput(stream []any) int64 {
	var first int64
	for _, item := range stream {
		record := obj(item)
		var field string
		switch record["type"] {
		case "chunk":
			switch obj(record["chunk"])["type"] {
			case "text-delta", "reasoning-delta", "tool-call-delta":
				field = "time"
			default:
				continue
			}
		case "text-chunks", "reasoning-chunks", "tool-call-chunks":
			field = "time0"
		default:
			continue
		}
		if at, ok := integer(record[field]); ok && at > 0 && (first == 0 || at < first) {
			first = at
		}
	}
	return first
}

func turnMark(marks []TurnMark, e object, seq int64) []TurnMark {
	at, ok := integer(e["time"])
	if !ok || at <= 0 {
		return marks
	}
	d := obj(e["data"])
	m := TurnMark{Seq: seq, Time: at, Kind: str(e["type"])}
	switch m.Kind {
	case "step/start", "llm/retry", "assistant/attempt", "assistant/message":
		m.Step, _ = integer(d["step"])
		if m.Kind == "assistant/attempt" || m.Kind == "assistant/message" {
			m.First = firstOutput(list(d["stream"]))
		}
		if u := obj(d["usage"]); m.Kind == "assistant/message" && u != nil {
			m.Usage = &StepUsage{}
			m.Usage.Input, _ = integer(u["inputTokens"])
			m.Usage.Read, _ = integer(u["cacheReadTokens"])
			m.Usage.Write, _ = integer(u["cacheWriteTokens"])
			m.Usage.Output, _ = integer(u["outputTokens"])
			m.Usage.Reasoning, _ = integer(u["reasoningTokens"])
		}
	case "tool/call":
		m.Call = linkMark(str(d["callId"]))
		m.Question = d["name"] == "ask_user_question"
	case "tool/result":
		msg := obj(d["message"])
		m.Call = linkMark(toolCallID(msg))
		m.Failed = msg["isError"] == true || obj(d["error"]) != nil
	case "approval/asked", "approval/decided":
		m.Approval = linkMark(str(d["id"]))
		m.Call = linkMark(str(d["callId"]))
	case "step/end", "user/message":
	default:
		return marks
	}
	return append(marks, m)
}
