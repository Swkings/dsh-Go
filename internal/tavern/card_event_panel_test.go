package tavern

import (
	"slices"
	"strings"
	"testing"
)

func TestCardEventPanelImported(t *testing.T) {
	for _, tc := range []struct {
		state, issue string
	}{
		{`"dshgoDirectorEventRuntime":{"version":1,"pendingPrompts":[{"id":"secret","text":"never echo"}]}`, ""},
		{`"dshgoDirectorEventRuntime":{"version":1,"consumed":[{"eventId":1}],"pendingPrompts":[{"id":"x","text":"never echo"}]}`, "card_event_runtime_consumed"},
		{`"dshgoDirectorEventRuntime":null`, "card_event_runtime_version"},
		{`"dshgoPackDefinitionConfigId":"archived"`, "gameplay_state_unavailable"},
		{`"dshgoDirectorProtected":true`, "director_protected"},
	} {
		history := "{}\n" + `{"mes":"A","extra":{"dshgo":{"tavernState":{` + tc.state + `},"directorEventIssues":[{"code":"not a code"}],"directorEventEffects":[{"type":"notice","text":"visible"},{"type":"unlock","id":"land"},{"type":"prompt","text":"never echo"}]}}}`
		l, card, id := directorLibrary(t, eventCardJSON(), history)
		v, err := l.Director(card, id)
		if err != nil {
			t.Fatal(err)
		}
		snapshot := v.Events
		raw := string(encoded(snapshot))
		if strings.Contains(raw, "never echo") || strings.Contains(raw, "not a code") || strings.Contains(raw, "secret") || snapshot["valid"] != (tc.issue == "") {
			t.Fatal(snapshot)
		}
		if tc.issue == "" {
			if snapshot["pending"] != 1 || snapshot["handlers"] != 2 || !slices.Equal(snapshot["unlocks"].([]string), []string{"land"}) || !strings.Contains(raw, "visible") {
				t.Fatal(snapshot)
			}
		} else if strings.Contains(raw, "visible") || !slices.Contains(snapshot["issues"].([]string), tc.issue) {
			t.Fatal(snapshot)
		}
		original, err := l.Export(card, id)
		if err != nil || string(original) != history {
			t.Fatal("inspection modified imported history", err)
		}
	}
}
