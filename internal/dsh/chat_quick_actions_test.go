package dsh

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChatUIQuickActions(t *testing.T) {
	input := `{"version":1,"hide":["tokenCount"],"composer":{"quickActions":[
		null,{"label":false},{"Label":"wrong case","action":{"type":"send","text":"ignored"}},
		{"label":"one","action":{"type":"send","text":123}},
		{"label":"\r\none\t 🌍\u0080","action":{"type":"send","text":"\ufeffA\r\nB\rC\nD\tE\u0000\n"}},
		{"label":" \u2028😀123456789XYZ","action":{"type":"send","text":"second"}},
		{"label":"x","action":{"type":"command","name":"plan","args":"never"}},
		{"label":"x","action":{"type":"link","url":"https://example.invalid"}},
		{"label":"x","action":{"type":"open","page":"settings"}},
		{"label":"<b>ok","action":{"type":"send","text":"plain","name":"unused","url":"unused"}}
	]}}`
	hidden, valid := parseChatUI(input)
	if !valid || !hidden.TokenCount || hidden.QuickActions != (chatQuickActions{
		{Label: "one  🌍", Text: "A\nB\nC\nD\tE"},
		{Label: "😀123456789", Text: "second"},
		{Label: "<b>ok", Text: "plain"},
	}) {
		t.Fatal("unexpected quick action normalization")
	}
	wire, err := json.Marshal(hidden)
	if err != nil || strings.Contains(string(wire), "never") || strings.Contains(string(wire), "unused") || strings.Contains(string(wire), "example.invalid") {
		t.Fatal("non-text action data escaped")
	}
}

func TestChatUIQuickActionLimits(t *testing.T) {
	phrase := strings.Repeat("🎯", 2000)
	input := `{"version":1,"composer":{"quickActions":[
		{"label":"over","action":{"type":"send","text":"` + phrase + `!"}},
		{"label":"first","action":{"type":"send","text":"` + phrase + `"}},
		{"label":"unknown page","action":{"type":"open","page":"other"}},
		{"label":"bad","action":{"type":"command","name":"bad name"}},
		{"label":"bad","action":{"type":"link","url":"https://example.invalid/%zz"}},
		{"label":"link","action":{"type":"link","url":"HTTPS://example.invalid"}},
		{"label":"cmd","action":{"type":"command","name":"/plan","args":"a"}},
		{"label":"open","action":{"type":"open","page":"jobs"}},
		{"label":"5","action":{"type":"send","text":"5"}},
		{"label":"6","action":{"type":"send","text":"6"}},
		{"label":"7","action":{"type":"send","text":"7"}},
		{"label":"8","action":{"type":"send","text":"8"}},
		{"label":"9","action":{"type":"send","text":"9"}}
	]}}`
	hidden, valid := parseChatUI(input)
	if !valid || hidden.QuickActions != (chatQuickActions{{"first", phrase}, {"5", "5"}, {"6", "6"}, {"7", "7"}, {"8", "8"}}) {
		t.Fatal("invalid actions consumed a slot or unsupported actions exposed a ninth item")
	}
}

func TestChatUIQuickActionIsolation(t *testing.T) {
	for _, value := range []string{
		"  /permission", " /_cmd", "new\n/plan yes", "go /skill now", "ht\x00tps://example.invalid",
		"www.example.invalid", "javascript:action", "a\u202eb", "secret=fixture", "<dsh-note>hidden</dsh-note>", "[dsh-ui reply] heading",
	} {
		raw, _ := json.Marshal(value)
		text := `{"version":1,"hide":["goalBar"],"composer":{"quickActions":[
		{"label":"insert","action":{"type":"send","text":` + string(raw) + `}},
		{"label":` + string(raw) + `,"action":{"type":"send","text":"plain"}}]}}`
		hidden, valid := parseChatUI(text)
		wire, err := json.Marshal(hidden)
		if !valid || !hidden.GoalBar || err != nil || strings.Contains(string(wire), "quickActions") {
			t.Fatal("unsafe snippet or label escaped the projection")
		}
	}
}
