package mobile

import "testing"

func TestCompanionActivity(t *testing.T) {
	idle := WidgetState{Activity: "idle"}
	for _, tc := range []struct {
		activity    string
		asOf, until any
		want        WidgetState
	}{
		{"play", 1000., 1001., WidgetState{"play", 1}},
		{"rest", 500., 900500., WidgetState{"rest", 900000}},
		{"snack", 0., 45000., WidgetState{"snack", 45000}},
		{"play", 1000., 1000., idle},
		{"rest", 1000., 999., idle},
		{"idle", 1000., 1030., idle},
		{"private", 1000., 1030., idle},
		{"play", nil, 4., idle},
		{"play", 2., nil, idle},
		{"play", 2., 2.5, idle},
		{"play", 1.5, 2., idle},
		{"play", -1., 2., idle},
		{"snack", 2., float64(1 << 53), idle},
		{"rest", 1., float64(1 << 34), WidgetState{"rest", 1<<34 - 1}},
		{"snack", "private", 45000., idle},
	} {
		snapshot := map[string]any{"asOf": tc.asOf, "state": map[string]any{"activity": tc.activity, "activityUntil": tc.until}}
		if got := CompanionActivity(snapshot); got != tc.want {
			t.Error("incorrect activity or duration", tc.activity)
		}
	}
}
