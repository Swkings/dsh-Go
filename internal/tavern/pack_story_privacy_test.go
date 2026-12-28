package tavern

import (
	"bytes"
	"testing"
)

func TestPackStoryIssuePrivacy(t *testing.T) {
	l, host, chat := directorLibrary(t, directorCardJSON, "")
	v := turnStoryPack(t, l, "conditional", "1", `{"story":{"private-note":true,"acts":[{"id":"a","minTurns":2,"when":{"/":[1,0]}}]}}`)
	addBound(t, l, PackTarget{Kind: "global"}, v)
	if _, err := l.SetDirector(host, chat, true, 1000); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := l.Generate(t.Context(), host, chat, "sail", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	view := directorIdle(t, l, host, chat)
	portable, err := l.Export(host, chat)
	if err != nil {
		t.Fatal(err)
	}
	for label, raw := range map[string][]byte{"panel": encoded(view.Story), "jsonl": portable} {
		if bytes.Contains(raw, []byte("private-note")) || !bytes.Contains(raw, []byte("story_condition")) {
			t.Error(label, "expected only the failed condition, never annotation paths")
		}
	}
}
