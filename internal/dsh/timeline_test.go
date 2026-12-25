package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
)

func TestTimelineOwnerWire(t *testing.T) {
	const noteID = "note-0123456789abcdef"
	draft := false
	task := TimelineTarget{Kind: "task", Tree: "tree", Task: "task"}
	report := TimelineTarget{Kind: "report", Report: "report"}
	tests := []struct {
		edit TimelineEdit
		want object
	}{
		{TimelineEdit{Action: "import", ID: "i", Content: "{}", Copy: true, Continue: true},
			object{"id": "i", "content": "{}", "copy": true, "continue": true}},
		{TimelineEdit{Action: "import", ID: "i", Content: "{}"},
			object{"id": "i", "content": "{}", "copy": false, "continue": false}},
		{TimelineEdit{Action: "remove", Tree: "tree"}, object{"tree": "tree"}},
		{TimelineEdit{Action: "remove", Tree: "tree", Draft: &draft}, object{"tree": "tree", "draft": false}},
		{TimelineEdit{Action: "control", Target: task, ID: noteID, Intent: "pause", Text: "pause"},
			object{"id": noteID, "target": object{"kind": "task", "tree": "tree", "task": "task"}, "intent": "pause", "text": "pause"}},
		{TimelineEdit{Action: "delivery", ID: noteID, Delivery: "unknown"}, object{"id": noteID, "delivery": "unknown"}},
		{TimelineEdit{Action: "annotate", ID: noteID, Target: report, Text: "Q"},
			object{"id": noteID, "target": object{"kind": "report", "report": "report"}, "text": "Q"}},
		{TimelineEdit{Action: "priority", Tree: "tree", Task: "task", Priority: "P0"}, object{"tree": "tree", "task": "task", "priority": "P0"}},
		{TimelineEdit{Action: "priority", Tree: "tree", Task: "task", Text: "not part of the edit"}, object{"tree": "tree", "task": "task", "priority": nil}},
	}
	var calls atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		i := int(calls.Add(1)) - 1
		var req object
		if i >= len(tests) || r.Method != "POST" || r.URL.Path != "/mounted/timeline/edit" ||
			r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&req) != nil ||
			req["type"] != "client-request" || req["method"] != "edit" || str(req["rpcId"]) == "" {
			t.Error("unexpected request, prompt, or fallback")
			return
		}
		row := tests[i]
		row.want["sessionId"], row.want["action"] = "s", row.edit.Action
		if !reflect.DeepEqual(req["payload"], row.want) {
			t.Error("incorrect raw edit payload", i)
		}
		result := object{"action": row.edit.Action}
		switch row.edit.Action {
		case "import":
			result["tree"], result["reused"], result["notified"] = "tree", false, true
		case "remove":
			result["removed"], result["notified"] = true, true
		case "annotate", "control":
			note := object{"id": noteID, "target": row.edit.Target, "text": row.edit.Text, "createdAt": 123456789}
			if row.edit.Action == "control" {
				result["dispatch"] = false
				note["control"] = object{"action": "pause", "delivery": "accepted", "outcome": object{"status": "applied", "at": 123456800}}
			} else {
				note["reply"] = object{"text": "A", "createdAt": 123456810}
			}
			result["annotation"], result["context"] = note, object{"title": "context"}
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": req["rpcId"], "result": object{"ok": true, "value": result}})
	})
	c.base += "/mounted"
	if !c.CanEditTimeline() || calls.Load() != 0 {
		t.Fatal("transport probe issued an edit")
	}
	for i, row := range tests {
		got, err := c.EditTimeline(t.Context(), "s", row.edit)
		if err != nil || got == nil || got.Action != row.edit.Action || int(calls.Load()) != i+1 {
			t.Fatal("edit not acknowledged exactly once", i, err)
		}
		switch got.Action {
		case "import":
			if got.Tree != "tree" || !got.Notified || got.Reused {
				t.Fatal("import receipt")
			}
		case "remove":
			if !got.Notified || !got.Removed || got.Draft {
				t.Fatal("remove receipt")
			}
		case "control":
			receipt := got.Annotation.Control
			if got.Dispatch || receipt.Delivery != "accepted" || receipt.Outcome == nil || receipt.Outcome.Status != "applied" || receipt.Outcome.At != 123456800 {
				t.Fatal("completed request re-dispatched")
			}
		case "annotate":
			n := got.Annotation
			if n.ID != noteID || n.Target != report || n.CreatedAt != 123456789 || n.Reply == nil ||
				n.Reply.Text != "A" || n.Reply.CreatedAt != 123456810 || obj(got.Context)["title"] != "context" {
				t.Fatal("missing report context or reply")
			}
		}
	}
}

func TestTimelineRestricted(t *testing.T) {
	var posts atomic.Int32
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/" {
			posts.Add(1)
			w.WriteHeader(403)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: uuid()})
		http.Redirect(w, r, "/", 303)
	}))
	defer host.Close()
	ctx := t.Context()
	paired, err := LoginPaired(ctx, host.URL, uuid(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer paired.Close()
	for _, c := range []*Client{paired, {tunnel: &remote.Session{}}, {}} {
		if c.CanEditTimeline() {
			t.Fatal("client without owner authority")
		}
		got, err := c.EditTimeline(ctx, "s", TimelineEdit{Action: "remove", Tree: "tree"})
		if got != nil || err != nil {
			t.Fatal("unsupported transport attempted edit")
		}
	}
	c, err := Login(ctx, host.URL, uuid())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, edit := range []TimelineEdit{
		{Action: "../api/session/prompt"},
		{Action: "control", Target: TimelineTarget{Kind: "report", Report: "r"}, ID: "id", Intent: "pause", Text: "pause"},
		{Action: "control", Target: TimelineTarget{Kind: "tree", Tree: "t"}, ID: "id", Intent: "delete", Text: "pause"},
		{Action: "annotate", Target: TimelineTarget{Kind: "task", Tree: "t"}, ID: "id", Text: "note"},
		{Action: "delivery", ID: "id", Delivery: "sending"},
		{Action: "priority", Tree: "t", Task: "task", Priority: "P4"},
		{Action: "import", ID: "id", Content: strings.Repeat("x", TimelineCheckpointBytes+1)},
	} {
		if _, err := c.EditTimeline(ctx, "s", edit); !errors.Is(err, ErrTimelineEdit) {
			t.Fatal("invalid edit sent", edit.Action)
		}
	}
	c.routes = map[string]subagent{"child": {parent: "s"}}
	if _, err = c.EditTimeline(ctx, "child", TimelineEdit{Action: "remove", Tree: "tree"}); !errors.Is(err, ErrTimelineEdit) || posts.Load() != 0 {
		t.Fatal("owner or target guard issued a request")
	}
}

func TestTimelineErrors(t *testing.T) {
	for _, status := range []int{404, 401, 403, 405, 500} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) })
		got, err := c.EditTimeline(t.Context(), "s", TimelineEdit{Action: "remove", Tree: "tree"})
		if got != nil {
			t.Fatal("unexpected success", status)
		}
		if status == 404 {
			if err != nil {
				t.Fatal("missing channel misreported")
			}
		} else if refusal, ok := errors.AsType[*HTTPError](err); !ok || refusal.Status != status {
			t.Fatal("HTTP refusal hidden", status)
		}
	}
	for _, reason := range []string{"business", "invalid JSON", "wrong id", "wrong action", "missing flag", "unknown draft"} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			var req object
			json.NewDecoder(r.Body).Decode(&req)
			value := object{"action": "remove", "removed": false, "notified": false}
			result := object{"ok": true, "value": value}
			response := object{"type": "server-response", "rpcId": req["rpcId"], "result": result}
			switch reason {
			case "business":
				response["rpcId"] = "invalid-request"
				result["ok"], result["error"] = false, object{"code": "timeline/forbidden", "message": "private diagnostic"}
			case "invalid JSON":
				io.WriteString(w, "{")
				return
			case "wrong id":
				response["rpcId"] = "wrong"
			case "wrong action":
				value["action"] = "priority"
			case "missing flag":
				delete(value, "removed")
			case "unknown draft":
				value["draft"] = "no"
			}
			json.NewEncoder(w).Encode(response)
		})
		_, err := c.EditTimeline(t.Context(), "s", TimelineEdit{Action: "remove", Tree: "tree"})
		if reason == "business" {
			if e, ok := errors.AsType[*RemoteError](err); !ok || e.Code != "timeline/forbidden" || e.Message != "" {
				t.Fatal("business refusal lost or diagnostics leaked")
			}
		} else if !errors.Is(err, errProtocol) {
			t.Fatal("invalid receipt accepted", reason)
		}
	}
}

func TestTimelineDisconnect(t *testing.T) {
	started := make(chan struct{})
	var calls atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if calls.Add(1) == 1 {
			close(started)
		}
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
			t.Error("disconnected writer still active")
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.EditTimeline(ctx, "s", TimelineEdit{Action: "remove", Tree: "t"})
		done <- err
	}()
	select {
	case <-started:
		c.Close()
	case <-ctx.Done():
		t.Fatal("no request")
	}
	if err := <-done; !errors.Is(err, context.Canceled) || calls.Load() != 1 {
		t.Fatal("ambiguous write retried or reported as success")
	}
}

func TestTimelineDispatchIdentity(t *testing.T) {
	for _, action := range []string{"control", "annotate"} {
		edit := TimelineEdit{Action: action, ID: "id", Target: TimelineTarget{Kind: "tree", Tree: "tree"}, Text: "request", Intent: "pause"}
		fields := []string{"id", "target", "text", "createdAt", "replyShape"}
		if action == "control" {
			fields = append(fields, "intent", "delivery", "outcome", "reply", "dispatch")
		}
		for _, key := range fields {
			note := object{"id": "id", "text": "request", "createdAt": float64(10), "target": object{"kind": "tree", "tree": "tree"}}
			result := object{"action": action, "annotation": note}
			control := object{"action": "pause", "delivery": "sending"}
			if action == "control" {
				result["dispatch"] = true
				note["control"] = control
			}
			if _, err := edit.result(result); err != nil {
				t.Fatal("valid receipt rejected", action, err)
			}
			switch key {
			case "id", "text":
				note[key] = "changed"
			case "target":
				note["target"] = object{"kind": "tree", "tree": "other"}
			case "createdAt":
				note["createdAt"] = 0.5
			case "replyShape":
				note["reply"] = object{"text": "answer"}
			case "intent":
				control["action"] = "resume"
			case "delivery":
				control["delivery"] = "accepted"
			case "outcome":
				control["outcome"] = object{"status": "completed", "at": float64(12)}
			case "reply":
				note["reply"] = object{"text": "answer", "createdAt": float64(12)}
			case "dispatch":
				result["dispatch"] = 1
			}
			if _, err := edit.result(result); !errors.Is(err, errProtocol) {
				t.Fatal("mismatched receipt authorized a prompt", action, key)
			}
		}
	}
}
