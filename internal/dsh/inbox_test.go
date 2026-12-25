package dsh

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
)

func inboxPrompt(id, source string, parts ...object) object {
	return object{"id": id, "role": "user", "source": object{"kind": source}, "content": parts}
}

func TestInboxMutation(t *testing.T) {
	text := object{"type": "text", "text": "hi"}
	steps := []object{
		inboxPrompt("note", "team-message", text),
		inboxPrompt("job", "tool-jobs", text),
		inboxPrompt("first", "user", text),
	}
	waiting := []object{
		inboxPrompt("photo", "user", text, object{"type": "image", "data": "ignored"}),
		inboxPrompt("move", "user", text, text),
	}
	var changed atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		id, args := readCall(t, r)
		req := obj(args["request"])
		if req["sessionId"] != "main" {
			t.Error("wrong session")
		}
		var value object
		switch r.URL.Path {
		case "/api/session/projections":
			rows, next := steps, waiting
			if changed.Load() > 0 {
				rows = append(rows, waiting[1])
				next = waiting[:1]
			}
			value = object{"values": object{"inbox": object{"next-step": rows, "next-turn": next}}}
		case "/api/session/updateQueue":
			if req["itemId"] != "move" || obj(req["action"])["kind"] != "steer" || len(obj(req["action"])) != 1 {
				t.Error("wrong action")
			}
			changed.Add(1)
			value = object{"accepted": true}
		default:
			t.Error("unexpected method")
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true, "value": value}})
	})
	before, err := c.SessionInbox(t.Context(), "main")
	if err != nil || !before.Supported || len(before.Items) != 4 {
		t.Fatal("unexpected inbox", err)
	}
	job, first, pic, moved := before.Items[0], before.Items[1], before.Items[2], before.Items[3]
	if !job.Background || job.Text != "" || job.Human || first.ID != "first" || first.Slot != "next-step" ||
		pic.Attachments != 1 || pic.Text != "hi" || moved.Text != "hihi" || moved.Slot != "next-turn" {
		t.Fatal("invalid projection")
	}
	for _, x := range []struct {
		row          InboxItem
		action, edit string
	}{
		{job, "remove", ""}, {first, "steer", ""}, {pic, "edit", "changed"}, {moved, "edit", "  "}, {moved, "other", ""},
	} {
		if _, err = c.UpdateInbox(t.Context(), "main", x.row.ID, x.row.Revision, x.action, x.edit); err == nil {
			t.Fatal("illegal update")
		}
	}
	after, err := c.UpdateInbox(t.Context(), "main", moved.ID, moved.Revision, "steer", "")
	if err != nil || len(after.Items) != 4 || after.Items[2].ID != "move" || after.Items[2].Slot != "next-step" || changed.Load() != 1 {
		t.Fatal("steer readback", err)
	}
	if _, err = c.UpdateInbox(t.Context(), "main", moved.ID, moved.Revision, "remove", ""); err == nil || changed.Load() != 1 {
		t.Fatal("stale row accepted")
	}
}

func TestInboxNoReplay(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		var writes atomic.Int32
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			id, args := readCall(t, r)
			var value object
			if r.URL.Path == "/api/session/updateQueue" {
				writes.Add(1)
				action := obj(obj(args["request"])["action"])
				if action["kind"] != "edit" || obj(list(action["content"])[0])["text"] != "after" {
					t.Error("edit shape")
				}
				if !accepted {
					w.WriteHeader(503)
					return
				}
				value = object{"accepted": true}
			} else if writes.Load() > 0 {
				w.WriteHeader(503)
				return
			} else {
				value = object{"values": object{"inbox": object{"next-step": []object{}, "next-turn": []object{inboxPrompt("a", "user", object{"type": "text", "text": "before"})}}}}
			}
			json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true, "value": value}})
		})
		inbox, err := c.SessionInbox(t.Context(), "main")
		if err != nil || len(inbox.Items) != 1 {
			t.Fatal(err)
		}
		item := inbox.Items[0]
		out, err := c.UpdateInbox(t.Context(), "main", item.ID, item.Revision, "edit", "after")
		if writes.Load() != 1 || accepted && (err != nil || !out.ReadFailed) || !accepted && (err == nil || err.Error() != "session/inbox-unconfirmed") {
			t.Fatal("incorrect receipt handling", err)
		}
	}
}
