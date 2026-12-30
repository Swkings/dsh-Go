package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const foregroundCaps = `{"v":1,"hostStoreId":"tasks","durableAcceptance":true,"kinds":["host.notes_to_todo"],"afterExit":["continue"],"notesForeground":true,"artifactRead":true,"pauseBehavior":"waiting"}`

func foregroundInput() object {
	return object{"kind": notesTask, "hostStoreId": "tasks", "taskId": "one", "hostExecutionId": "exec", "expectedTaskRev": 2,
		"foregroundId": "local", "origin": object{"sourceSessionId": "room", "messageId": "msg", "itemNo": 0},
		"expectedArgs": object{"folderRef": "notes", "outputDirRef": "out", "outputName": "todo.md"}}
}

func foregroundReceipt() object {
	p := foregroundInput()
	return object{"v": 1, "hostStoreId": "tasks", "taskId": "one", "hostExecutionId": "exec", "kind": notesTask,
		"taskRev": 2, "state": "waiting", "runnerReceiptSeq": 5, "originalCreatePresent": true, "origin": p["origin"],
		"agreement": object{"afterExit": "pause", "args": p["expectedArgs"]}, "cancelRequested": false, "steps": []any{}, "artifacts": []any{}}
}

func foregroundHost(t *testing.T, caps string, receipt object, stream http.HandlerFunc) (*Client, *atomic.Int32) {
	t.Helper()
	var posts atomic.Int32
	c := taskHost(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + taskPath + "/capabilities":
			io.WriteString(w, caps)
		case "GET " + taskPath + "/one":
			if r.URL.RawQuery != "hostStoreId=tasks" {
				t.Error("wrong store")
			}
			json.NewEncoder(w).Encode(receipt)
		case "POST " + taskPath + "/one/foreground":
			posts.Add(1)
			var got object
			want := object{"v": 1.0, "hostStoreId": "tasks", "hostExecutionId": "exec", "taskRev": 2.0, "sourceSessionId": "room"}
			if json.NewDecoder(r.Body).Decode(&got) != nil || !reflect.DeepEqual(got, want) {
				t.Error("wrong foreground payload")
			}
			w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
			stream(w, r)
		default:
			t.Error("unexpected request, withdrawal must not cancel a task")
			w.WriteHeader(http.StatusNotFound)
		}
	})
	return c, &posts
}

func TestCompanionForegroundAdmission(t *testing.T) {
	for _, change := range []string{"capability", "store", "execution", "message", "item", "source", "args", "revision",
		"terminal", "cancelled", "expired", "continue", "not notes", "stop first"} {
		t.Run(change, func(t *testing.T) {
			p, doc, caps := foregroundInput(), foregroundReceipt(), foregroundCaps
			agreement, origin := obj(doc["agreement"]), obj(doc["origin"])
			want := errTaskConflict
			switch change {
			case "capability":
				caps = strings.Replace(caps, `"notesForeground":true,`, "", 1)
				want = errTaskUnavailable
			case "store":
				doc["hostStoreId"], want = "other", errTaskStore
			case "execution":
				doc["hostExecutionId"], want = "next", errTaskExecution
			case "message":
				origin["messageId"] = "next"
			case "item":
				origin["itemNo"] = 1
			case "source":
				origin["sourceSessionId"] = "other"
			case "args":
				obj(agreement["args"])["outputDirRef"] = "other"
			case "revision":
				doc["taskRev"] = 3
			case "terminal":
				doc["state"] = "done"
			case "cancelled":
				doc["cancelRequested"] = true
			case "expired":
				agreement["deadlineAtMs"] = 10
			case "continue":
				agreement["afterExit"] = "continue"
			case "not notes":
				p["kind"], want = receiptTask, errTaskInvalid
			}
			c, posts := foregroundHost(t, caps, doc, func(http.ResponseWriter, *http.Request) { t.Error("unexpected foreground") })
			if change == "stop first" {
				stop := maps.Clone(p)
				delete(stop, "expectedArgs")
				if _, err := c.Companion(t.Context(), "stopTaskForeground", stop); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := c.Companion(t.Context(), "runTaskForeground", p); !errors.Is(err, want) || posts.Load() != 0 {
				t.Fatalf("got %v, want %v before POST", err, want)
			}
		})
	}
}

func TestCompanionForegroundFrames(t *testing.T) {
	for _, change := range []string{"complete", "partial JSON", "oversize", "empty", "media", "revision", "regression",
		"changed receipt", "execution", "original", "interrupted"} {
		t.Run(change, func(t *testing.T) {
			first, final := foregroundReceipt(), foregroundReceipt()
			final["runnerReceiptSeq"], final["state"] = 6, "done"
			want := errTaskUnknown
			switch change {
			case "complete":
				want = nil
			case "revision":
				final["taskRev"], want = 3, errTaskConflict
			case "regression":
				final["runnerReceiptSeq"] = 4
			case "changed receipt":
				final["runnerReceiptSeq"] = 5
			case "execution":
				final["hostExecutionId"] = "other"
			case "original":
				obj(final["origin"])["messageId"], want = "other", errTaskConflict
			}
			c, posts := foregroundHost(t, foregroundCaps, first, func(w http.ResponseWriter, r *http.Request) {
				switch change {
				case "empty":
					return
				case "media":
					w.Header().Set("Content-Type", "application/json")
				}
				json.NewEncoder(w).Encode(first)
				w.(http.Flusher).Flush()
				switch change {
				case "partial JSON":
					io.WriteString(w, `{"v":1`)
				case "oversize":
					io.WriteString(w, strings.Repeat(" ", 1<<20)+"{}")
				case "interrupted":
					panic(http.ErrAbortHandler)
				default:
					b, _ := json.Marshal(final)
					w.Write(b)
				}
			})
			p := foregroundInput()
			v, err := c.Companion(t.Context(), "runTaskForeground", p)
			if !errors.Is(err, want) || err != nil && v != nil ||
				err == nil && (v["runnerReceiptSeq"] != 6.0 || v["state"] != "done") {
				t.Fatalf("got %v, want %v and only the final confirmed snapshot", err, want)
			}
			if _, err := c.Companion(t.Context(), "runTaskForeground", p); !errors.Is(err, errTaskConflict) || posts.Load() != 1 {
				t.Fatal("replayed local foreground id")
			}
		})
	}
}

func TestCompanionForegroundWithdrawal(t *testing.T) {
	for _, change := range []string{"stop before headers", "ctx", "client closed"} {
		t.Run(change, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			run, withdraw := context.WithCancel(ctx)
			defer withdraw()
			started, closed := make(chan struct{}), make(chan struct{})
			c, posts := foregroundHost(t, foregroundCaps, foregroundReceipt(), func(w http.ResponseWriter, r *http.Request) {
				if change != "stop before headers" {
					json.NewEncoder(w).Encode(foregroundReceipt())
					w.(http.Flusher).Flush()
				}
				close(started)
				select {
				case <-r.Context().Done():
					close(closed)
				case <-ctx.Done():
				}
			})
			p := foregroundInput()
			done := make(chan error, 1)
			go func() {
				_, err := c.Companion(run, "runTaskForeground", p)
				done <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("foreground did not start")
			}
			switch change {
			case "stop before headers":
				wrong := maps.Clone(p)
				wrong["hostExecutionId"] = "other"
				if _, err := c.Companion(ctx, "stopTaskForeground", wrong); !errors.Is(err, errTaskConflict) {
					t.Fatal("stale stop accepted")
				}
				if result, err := c.Companion(ctx, "stopTaskForeground", p); err != nil || result["stopped"] != true {
					t.Fatal("stop failed", err)
				}
			case "ctx":
				withdraw()
			case "client closed":
				c.Close()
			}
			select {
			case <-closed:
			case <-ctx.Done():
				t.Fatal("foreground remained open")
			}
			if err := <-done; !errors.Is(err, errTaskUnknown) || posts.Load() != 1 {
				t.Fatal("missing uncertainty after withdrawal", err)
			}
		})
	}
}

func TestCompanionForegroundApproval(t *testing.T) {
	for _, finishFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "live", true: "expired"}[finishFirst], func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			before, frame, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var decisions atomic.Int32
			doc := foregroundReceipt()
			doc["approval"] = object{"taskRev": 2.0, "stepKey": "writePage", "agentId": "agent",
				"eventId": "wire", "callId": nil, "approvalId": "audit"}
			c := taskHost(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case taskPath + "/capabilities":
					io.WriteString(w, foregroundCaps)
				case taskPath + "/one":
					json.NewEncoder(w).Encode(doc)
				case taskPath + "/one/foreground":
					close(before)
					select {
					case <-ctx.Done():
						return
					case <-frame:
					}
					w.Header().Set("Content-Type", "application/x-ndjson")
					json.NewEncoder(w).Encode(doc)
					w.(http.Flusher).Flush()
					select {
					case <-ctx.Done():
					case <-finish:
					}
				case "/api/$events/result":
					decisions.Add(1)
					id, args := readCall(t, r)
					if args["eventId"] != "wire" || obj(args["outcome"])["value"] != "rejected" {
						t.Error("wrong approval decision")
					}
					json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true}})
				default:
					t.Error("unexpected request")
				}
			})
			c.mux = &mux{clientID: "current", pending: map[string]pendingRequest{}}
			c.mux.hostEvent(ctx, object{"type": "waterfall", "agentId": "agent", "event": "approval/request",
				"eventId": "wire", "request": object{"toolName": "companion.notes.writePage"}})
			target := foregroundInput()
			done := make(chan error, 1)
			go func() {
				_, err := c.Companion(ctx, "runTaskForeground", target)
				done <- err
			}()
			select {
			case <-before:
			case <-ctx.Done():
				t.Fatal("foreground did not start")
			}
			p := maps.Clone(target)
			delete(p, "expectedArgs")
			delete(p, "origin")
			p["approval"] = doc["approval"]
			if _, err := c.Companion(ctx, "taskApproval", p); !errors.Is(err, errTaskConflict) {
				t.Fatal("accepted before first stream receipt")
			}
			close(frame)
			for {
				card, err := c.Companion(ctx, "taskApproval", p)
				if err == nil {
					p["occurrence"] = card["event"].(Event).EventID
					break
				}
				if !errors.Is(err, errTaskConflict) || ctx.Err() != nil {
					t.Fatal("missing matching approval", err)
				}
				time.Sleep(time.Millisecond)
			}
			p["decision"] = "rejected"
			other := maps.Clone(p)
			other["foregroundId"] = "other"
			if _, err := c.Companion(ctx, "respondTaskApproval", other); !errors.Is(err, errTaskConflict) {
				t.Fatal("a different owner could answer")
			}
			if !finishFirst {
				if _, err := c.Companion(ctx, "respondTaskApproval", p); err != nil || decisions.Load() != 1 {
					t.Fatal("current owner could not reject", err)
				}
			}
			close(finish)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if finishFirst {
				if _, err := c.Companion(ctx, "respondTaskApproval", p); !errors.Is(err, errTaskConflict) || decisions.Load() != 0 {
					t.Fatal("expired owner could still answer")
				}
			}
		})
	}
}
