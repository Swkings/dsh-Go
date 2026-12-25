package dsh

// Older seed markers are copied into nested forks. A version can only bind
// to the first personal prompt after the last marker, never to a later turn
// seen through a hole in the log or a delegated/injected user message.
func ownForkPrompt(e object) bool {
	data := obj(e["data"])
	source := obj(data["source"])
	_, delegated := source["principal"]
	return e["type"] == "user/message" && data["role"] == "user" && source["kind"] == "user" && !delegated
}

// The Host also appends an untagged end-seed when restoring a stored log.
// It cannot prove where the inherited prefix ended.
func forkBoundary(e object) bool {
	return e["type"] == "session/end-seed" && obj(e["data"])["inherited"] == true
}

func forkPromptTail(records []any, cursor int64) (first *int64, waiting bool) {
	previous := int64(-1)
	for _, raw := range records {
		event := obj(obj(raw)["event"])
		seq, ok := integer(event["seq"])
		if !ok || seq <= previous {
			return nil, false
		}
		switch {
		case forkBoundary(event):
			first, waiting = nil, true
		case seq != previous+1:
			first, waiting = nil, false
		case waiting && ownForkPrompt(event):
			first, waiting = &seq, false
		}
		previous = seq
	}
	if previous != cursor {
		return nil, false
	}
	return first, waiting
}
