package desktop

import (
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestCompanionTaskForegroundOwnership(t *testing.T) {
	type data = map[string]any
	const route = "/dsh-go/v1/companion/tasks"
	dirs := data{"input": "private notes", "output": "confirmed output"}
	args := data{"folderRef": "input", "outputDirRef": "output", "localDate": "2026-11-20", "timeZone": "UTC", "dateBy": "modified", "writeMode": "createNew", "outputName": "todo.md"}
	origin := data{"sourceSessionId": "companion", "messageId": "msg", "itemNo": 0.0}
	store := new(memoryStore)
	s := New(nil)
	defer s.ServiceShutdown()
	s.notes.store = store
	var posts atomic.Int32
	var receipt atomic.Value
	generation := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case route + "/capabilities":
			json.NewEncoder(w).Encode(data{"v": 1, "hostStoreId": "t", "durableAcceptance": true, "artifactRead": true, "kinds": []string{"host.notes_to_todo"}, "notesForeground": true, "pauseBehavior": "waiting", "afterExit": []string{"continue"}})
		case route:
			posts.Add(1)
			var body data
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["foregroundFolders"] != nil || body["connection"] != nil || body["afterExit"] != "pause" {
				t.Error("incorrect host payload")
			}
			picked := body["origin"].(data)
			if picked["sourceSessionId"] == "companion" || picked["sourceSessionId"] == "" || picked["messageId"] != "msg" {
				t.Error("source was not scoped")
			}
			receipt.Store(data{"v": 1, "hostStoreId": "t", "taskId": "one", "hostExecutionId": "exec", "kind": "host.notes_to_todo", "taskRev": 1, "runnerReceiptSeq": 1, "originalCreatePresent": true,
				"origin": picked, "agreement": data{"afterExit": "pause", "args": body["args"]}, "state": "waiting", "cancelRequested": false, "steps": []any{}, "artifacts": []any{}})
			panic(http.ErrAbortHandler)
		case route + "/one":
			json.NewEncoder(w).Encode(receipt.Load())
		default:
			t.Error("unexpected host request")
			w.WriteHeader(404)
		}
	})
	req := data{"connection": generation, "hostStoreId": "t", "taskId": "one", "kind": "host.notes_to_todo", "afterExit": "pause", "origin": origin, "args": args, "foregroundFolders": dirs}
	ctx := t.Context()
	store.locked = true
	if _, err := s.Companion(ctx, "createTask", req); !errors.Is(err, errNoteStorage) || posts.Load() != 0 {
		t.Fatal("posted without local proof", err)
	}
	store.locked = false
	if _, err := s.Companion(ctx, "createTask", req); err == nil || err.Error() != "companion/task-outcome-unknown" || posts.Load() != 1 {
		t.Fatal("missing lost reply", err)
	}
	if origin["sourceSessionId"] != "companion" || req["foregroundFolders"] == nil {
		t.Fatal("mutated caller")
	}
	delete(req, "args")
	delete(req, "foregroundFolders")
	value, err := s.Companion(ctx, "task", req)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := value.(data)
	if snapshot["canRunForeground"] != true || !reflect.DeepEqual(snapshot["foregroundFolders"], dirs) {
		t.Fatal("lost selection after recovery")
	}
	owner := foregroundNotes{store: store}
	p := data{"hostStoreId": "t", "taskId": "one", "hostExecutionId": "exec", "origin": snapshot["origin"]}
	if err := owner.prepare("runTaskForeground", p); err != nil || !reflect.DeepEqual(p["expectedArgs"], args) {
		t.Fatal("failed to resume original selection", err)
	}
	for key, v := range (data{"hostExecutionId": "other", "origin": origin, "hostStoreId": "new", "taskId": "two"}) {
		stale := maps.Clone(p)
		stale[key] = v
		if !errors.Is(owner.prepare("runTaskForeground", stale), errNoteOwner) {
			t.Error("unrelated foreground owner", key)
		}
	}
	for key, v := range (data{"hostExecutionId": "other", "origin": origin, "hostStoreId": "new", "cancelRequested": true, "agreement": data{"afterExit": "pause", "args": data{"folderRef": "other"}}}) {
		stale := maps.Clone(snapshot)
		stale[key] = v
		if err := owner.project(stale); err != nil || stale["canRunForeground"] != nil || stale["foregroundFolders"] != nil {
			t.Error("retained selection", key, err)
		}
	}
	snapshot["state"] = "cancelled"
	if err := owner.project(snapshot); err != nil || string(store.data) != "{}" || posts.Load() != 1 {
		t.Fatal("selection retained or submission replayed", err)
	}
}
