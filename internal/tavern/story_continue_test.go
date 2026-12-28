package tavern

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// Same denominator transition as the Dart story facade. The state tool
// succeeds even when the chapter condition can no longer be evaluated.
func TestStoryRejectedConditionAudit(t *testing.T) {
	const raw = `{"name":"Ada","first_mes":"Hello","extensions":{"dshgo":{
		"state":{"schema":{"type":"object","required":["denominator"],"properties":{"denominator":{"type":"integer","minimum":0,"maximum":10}}},"init":{"denominator":1}},
		"story":{"acts":[{"id":"hold","when":{"/":[0,{"var":"denominator"}]}}],
			"endings":[{"id":"old-success","title":"Existing unlock","when":true}]}}}}`
	set := func(n int) Channel {
		return directorMain(t, func(w http.ResponseWriter, _ []Message) {
			args := fmt.Sprintf(`{"ops":[{"op":"set","path":"/denominator","value":%d,"why":"change"}]}`, n)
			fmt.Fprint(w, directMessage(stateWireCall("update", args)))
		})
	}
	zero, one := set(0), set(1)
	for _, kind := range []string{"continue", "new"} {
		t.Run(kind, func(t *testing.T) {
			l, card, id := directorLibrary(t, raw, "")
			if _, err := l.SetDirector(card, id, true, 10); err != nil {
				t.Fatal(err)
			}
			path, err := l.path(card, id)
			if err != nil {
				t.Fatal(err)
			}
			read := func() (int, fields, fields) {
				t.Helper()
				tr, err := readTree(path)
				if err != nil {
					t.Fatal(err)
				}
				leaf := tr.leaf()
				var extra struct{ DSHGo fields }
				if err := json.Unmarshal(tr[leaf].Row["extra"], &extra); err != nil {
					t.Fatal(err)
				}
				return leaf, extra.DSHGo, tr.storyState(leaf)
			}
			emit := func(string) {}
			if _, err := l.Generate(t.Context(), card, id, "go", storyModel(t, "stop"), Channel{}, emit); err != nil {
				t.Fatal(err)
			}
			first, before, saved := read()
			if before["storyInvocation"] == nil || !bytes.Contains(before["storyEffects"], []byte("old-success")) {
				t.Fatal("missing initial unlock")
			}
			if kind == "continue" {
				_, err = l.ContinueReply(t.Context(), card, id, first, zero, Channel{}, emit)
			} else {
				_, err = l.Generate(t.Context(), card, id, "next", zero, Channel{}, emit)
			}
			if err != nil {
				t.Fatal(err)
			}
			leaf, after, current := read()
			if !stateEqual(stateRead(t, l, card, id).Values, storyObject{"denominator": 0}) || !bytes.Equal(current[storyKey], saved[storyKey]) {
				t.Fatal("expected new state with unchanged story progress")
			}
			if kind == "continue" {
				for _, key := range []string{"storyInvocation", "storyChanges", "storyEffects", "storyIssues"} {
					if first != leaf || !bytes.Equal(before[key], after[key]) {
						t.Errorf("continuation lost the successful %s", key)
					}
				}
			} else if first == leaf || after["storyInvocation"] != nil || after["storyChanges"] != nil ||
				after["storyEffects"] != nil || !bytes.Contains(after["storyIssues"], []byte("story_condition")) {
				t.Error("new reply should show only its own rejection")
			}
			runs, err := l.AgentRuns(card, id)
			if err != nil {
				t.Fatal(err)
			}
			var stories []AgentRun
			for _, run := range runs {
				if run.Kind == "story.rules" {
					stories = append(stories, run)
				}
			}
			if len(stories) != 2 || stories[0].Node != leaf || stories[0].Committed || stories[0].Issues == 0 ||
				stories[0].Effects != 0 || stories[1].Node != first || !stories[1].Committed || stories[1].Effects != 1 {
				t.Errorf("missing separate rejected attempt: %+v", stories)
			}
			if _, err := l.ContinueReply(t.Context(), card, id, leaf, one, Channel{}, emit); err != nil {
				t.Fatal(err)
			}
			_, retried, _ := read()
			if retried["storyInvocation"] == nil || bytes.Equal(before["storyInvocation"], retried["storyInvocation"]) ||
				retried["storyIssues"] != nil || string(retried["storyEffects"]) != "[]" {
				t.Error("later success should replace the prior audit without unlocking twice")
			}
		})
	}
}
