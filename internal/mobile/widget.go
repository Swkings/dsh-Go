package mobile

type WidgetState struct {
	Activity    string `json:"activity"`
	RemainingMS int64  `json:"remainingMs"`
}

// Host and device clocks need not agree. No Host timestamps, account or
// memory fields are part of the widget protocol.
func CompanionActivity(snapshot map[string]any) WidgetState {
	state, _ := snapshot["state"].(map[string]any)
	activity, _ := state["activity"].(string)
	switch activity {
	case "snack", "play", "rest":
		at, ok := snapshot["asOf"].(float64)
		until, valid := state["activityUntil"].(float64)
		if ok && valid && at >= 0 && until > at && until < 1<<53 &&
			at == float64(int64(at)) && until == float64(int64(until)) {
			return WidgetState{activity, int64(until - at)}
		}
	}
	return WidgetState{Activity: "idle"}
}
