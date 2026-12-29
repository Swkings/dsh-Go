package dsh

import (
	"encoding/json"
	"strings"
)

// Keep both edges. A history page can end halfway through a turn, and the
// live stream can complete a turn that began in an earlier snapshot.
type TurnBoundary struct {
	Time      int64  `json:"time,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Seq       int64  `json:"seq"`
	Turn      int64  `json:"turn"`
	Start     bool   `json:"start"`
	Completed bool   `json:"completed"`
}

func boundary(e object, seq int64) TurnBoundary {
	data := obj(e["data"])
	turn, _ := integer(data["turn"])
	at, _ := integer(e["time"])
	var reason string
	if e["type"] == "turn/end" {
		kind := str(obj(data["reason"])["kind"])
		switch kind {
		case "completed", "aborted", "max-tokens", "error", "blocked", "interrupted":
			reason = kind
		}
	}
	return TurnBoundary{
		Time: at, Reason: reason,
		Seq:       seq,
		Turn:      turn,
		Start:     e["type"] == "turn/start",
		Completed: reason == "completed",
	}
}

// Only a nonempty text block with a known replay signature identifies a
// final answer. The replay payload itself must not be sent to the WebView.
func explicitAnswer(msg object, parts []any) bool {
	src := obj(msg["source"])
	replay := obj(src["replayState"])
	response := obj(replay["response"])
	blocks := list(replay["blocks"])
	if msg["role"] != "assistant" || src["kind"] != "model" || response["kind"] != "pi-ai" ||
		response["version"] != 2.0 || len(blocks) != len(parts) {
		return false
	}
	for i, part := range parts {
		item, block := obj(part), obj(blocks[i])
		if item["type"] != "text" || strings.TrimSpace(str(item["text"])) == "" || block["type"] != "text" {
			continue
		}
		var signature object
		if json.Unmarshal([]byte(str(block["textSignature"])), &signature) == nil && signature["v"] == 1.0 &&
			signature["phase"] == "final_answer" && str(signature["id"]) != "" {
			return true
		}
	}
	return false
}
