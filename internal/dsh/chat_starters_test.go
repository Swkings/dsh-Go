package dsh

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChatStartersProjection(t *testing.T) {
	title, subtitle := strings.Repeat("🌐", 20), strings.Repeat("😀", 40)
	cfg, ok := parseChatUI(`{"version":1, "emptyState":{"suggestions":[
		null,{"Title":"bad","action":{"type":"send","text":"invalid"}},
		{"title":"ignore","subtitle":null,"action":{"type":"send","text":"invalid"}},
		{"title":"ignore","subtitle":" \n","action":{"type":"send","text":"invalid"}},
		{"title":"ignored","action":{"type":"send","text":true}},
		{"title":"ignored","action":{"type":"send","text":"` + strings.Repeat("t", 2001) + `"}},
		{"title":"` + title + `!","subtitle":"` + subtitle + `!","action":{"type":"send","text":"\r\ntest\rbody\n","url":"ignored"}},
		{"title":"command","action":{"type":"command","name":"plan"}},
		{"title":"link","action":{"type":"link","url":"https://example.invalid"}},
		{"title":"setting","action":{"type":"open","page":"models"}},
		{"title":"\r\n hello\tthere","subtitle":"\t hint\nA \u2029","action":{"type":"send","text":"plain"}},
		{"title":"last","action":{"type":"send","text":"only"}},
		{"title":"past limit","action":{"type":"send","text":"ignored"}}
	]},"hide":["tokenCount"]}`)
	want := chatStarters{{title, subtitle, "test\nbody"}, {"hello there", "hint A", "plain"}, {Title: "last", Text: "only"}}
	if !ok || !cfg.TokenCount || cfg.starters != want {
		t.Fatal("unexpected v1 starter selection")
	}
	wire, err := json.Marshal(cfg)
	if err != nil || string(wire) != `{"turnFooter":false,"tokenCount":true}` {
		t.Fatal("empty-state suggestions escaped into live chat settings")
	}
	wire, err = json.Marshal(cfg.starters)
	if err != nil || !strings.HasSuffix(string(wire), `{"title":"last","text":"only"}]`) || strings.Contains(string(wire), "ignored") {
		t.Fatal("unexpected suggestion metadata")
	}
}

func TestChatStartersIsolation(t *testing.T) {
	for _, value := range []string{" /plan", "https://example.invalid", "secret=fixture", "\u202eevil", "[dsh-ui reply]", "<dsh-note>private"} {
		data, _ := json.Marshal(value)
		v := string(data)
		cfg, ok := parseChatUI(`{"version":1,"emptyState":{"suggestions":[
			{"title":` + v + `,"action":{"type":"send","text":"allowed"}},
			{"title":"allowed","subtitle":` + v + `,"action":{"type":"send","text":"allowed"}},
			{"title":"allowed","action":{"type":"send","text":` + v + `}}
		]}}`)
		if !ok || cfg.starters != (chatStarters{}) {
			t.Fatal("unsafe label, subtitle or action text crossed the boundary")
		}
	}
}

func TestChatStarterScope(t *testing.T) {
	rows := []Session{
		{SessionID: "blankChild", Origin: "subagent", Blank: true, UpdatedAt: 6},
		{SessionID: "child", Origin: "subagent", UpdatedAt: 5},
		{SessionID: "blank", Blank: true, UpdatedAt: 4},
		{SessionID: "current", UpdatedAt: 3},
		{SessionID: "older", UpdatedAt: 2},
	}
	var s starterScope
	for i, want := range []string{"blankChild", "child", "blank", "current", "current"} {
		s.update(rows[:i+1])
		if s.id != want {
			t.Fatal("wrong recent session for welcome screen")
		}
	}
	s.changed = make(chan struct{})
	prev := s.changed
	s.update(rows)
	select {
	case <-prev:
		t.Fatal("same session interrupted the observer")
	default:
	}
	s.update(nil)
	select {
	case <-prev:
	default:
		t.Fatal("cleared session list retained old observer")
	}
	if s.id != "" {
		t.Fatal("stale session retained")
	}
}
