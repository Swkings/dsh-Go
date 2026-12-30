package dsh

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const taskCaps = `{"v":1,"hostStoreId":"tasks","durableAcceptance":true,"kinds":["host.find_draft"],"afterExit":["continue"],"sourceRead":true,"artifactRead":true,"pauseBehavior":"waiting"}`
const taskReceipt = `{"v":1,"hostStoreId":"tasks","taskId":"one","hostExecutionId":"run","taskRev":1,"kind":"host.find_draft","runnerReceiptSeq":1,"state":"queued","steps":[],"artifacts":[],"originalCreatePresent":true,"origin":{"sourceSessionId":"companion","messageId":"msg","itemNo":0}}`

func taskHost(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	auth := uuid()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: auth})
			http.Redirect(w, r, "/test", http.StatusSeeOther)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(host.Close)
	c, err := Login(t.Context(), host.URL, auth)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestCompanionTaskReconciliation(t *testing.T) {
	for _, receipt := range []string{
		strings.Replace(taskReceipt, "msg", "another", 1),
		strings.Replace(taskReceipt, "find_draft", "compare_drafts", 1),
		strings.Replace(taskReceipt, `"itemNo":0`, `"itemNo":1`, 1),
		strings.Replace(taskReceipt, `"originalCreatePresent":true`, `"originalCreatePresent":false`, 1),
		strings.Replace(taskReceipt, `"origin":`, `"hostSessionId":"other","origin":`, 1),
	} {
		c := taskHost(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != taskPath+"/one" || r.URL.RawQuery != "hostStoreId=tasks" {
				t.Error("reconciliation must only read the original task")
			}
			io.WriteString(w, receipt)
		})
		result, err := c.Companion(t.Context(), "task", object{
			"hostStoreId": "tasks", "taskId": "one", "kind": findTask,
			"origin": object{"sourceSessionId": "companion", "messageId": "msg", "itemNo": 0},
		})
		if !errors.Is(err, errTaskExecution) || result != nil {
			t.Fatal("accepted a different creation receipt", err)
		}
	}
}

func TestCompanionTaskWriteReceipt(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body, want string
	}{
		{"known", 200, taskReceipt, ""},
		{"accepted", 201, taskReceipt, ""},
		{"dropped connection", 0, "", "companion/task-outcome-unknown"},
		{"incomplete JSON", 201, "{", "companion/task-outcome-unknown"},
		{"wrong origin", 201, strings.Replace(taskReceipt, "msg", "other", 1), "companion/task-outcome-unknown"},
		{"unknown", 503, `{"error":{"code":"companion/task-unavailable","message":"private"}}`, "companion/task-outcome-unknown"},
		{"conflict", 409, `{"error":{"code":"companion/task-conflict","message":"private"},"snapshot":{"secret":"private"}}`, "companion/task-conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes atomic.Int32
			c := taskHost(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET " + taskPath + "/capabilities":
					io.WriteString(w, taskCaps)
				case "POST " + taskPath:
					writes.Add(1)
					var sent object
					if json.NewDecoder(r.Body).Decode(&sent) != nil || sent["v"] != 1.0 || sent["taskRev"] != 1.0 || sent["taskId"] != "one" || sent["storeId"] != nil || sent["hostStoreId"] != "tasks" {
						t.Error("incorrect creation body")
					}
					if tc.status == 0 {
						panic(http.ErrAbortHandler)
					}
					w.WriteHeader(tc.status)
					io.WriteString(w, tc.body)
				case "GET " + taskPath + "/one":
					if r.URL.RawQuery != "hostStoreId=tasks" {
						t.Error("wrong reconciliation query")
					}
					io.WriteString(w, taskReceipt)
				default:
					t.Error("unexpected endpoint")
				}
			})
			body := object{"taskId": "one", "kind": findTask, "hostStoreId": "tasks", "storeId": "memory",
				"origin":    object{"sourceSessionId": "companion", "messageId": "msg", "itemNo": 0},
				"args":      object{"folderRef": "folder", "scope": "currentLevel", "localDate": "2026-11-20", "timeZone": "UTC", "dateBy": "modified", "extensions": []string{"md"}},
				"afterExit": "continue", "allowQueue": false}
			result, err := c.Companion(t.Context(), "createTask", body)
			if tc.want == "" {
				if err != nil || result["hostExecutionId"] != "run" {
					t.Fatal("lost acceptance", err)
				}
			} else if err == nil || err.Error() != tc.want || result != nil {
				t.Fatal("wrong refusal or untrusted reply")
			}
			if tc.want == errTaskUnknown.Error() {
				current, err := c.Companion(t.Context(), "task", body)
				if err != nil || current["hostExecutionId"] != "run" {
					t.Fatal("could not reconcile by original id", err)
				}
			}
			if writes.Load() != 1 {
				t.Fatal("write was replayed")
			}
		})
	}
}

func TestCompanionTaskOwnership(t *testing.T) {
	c := taskHost(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("rejected operation made a write")
		}
		switch r.URL.Path {
		case taskPath + "/capabilities":
			io.WriteString(w, taskCaps)
		case taskPath + "/one":
			io.WriteString(w, taskReceipt)
		default:
			t.Error("unexpected endpoint")
		}
	})
	change := object{"taskId": "one", "hostStoreId": "tasks", "hostExecutionId": "other", "kind": findTask, "operationId": "op", "expectedTaskRev": 1}
	for _, op := range []string{"cancelTask", "amendTask"} {
		if _, err := c.Companion(t.Context(), op, change); err != errTaskExecution {
			t.Fatal("accepted foreign execution", err)
		}
	}
	change["hostExecutionId"], change["expectedTaskRev"] = "run", 2
	if _, err := c.Companion(t.Context(), "cancelTask", change); err != errTaskConflict {
		t.Fatal("accepted stale revision", err)
	}
	for _, tc := range []struct {
		op   string
		p    object
		want error
	}{
		{"taskFolder", object{"storeId": "memory"}, errTaskInvalid},
		{"taskFolder", object{"hostStoreId": "memory", "path": "/private"}, errTaskStore},
		{"taskInput", object{"hostStoreId": "tasks", "name": "a.txt", "folderRef": "folder"}, errTaskUnavailable},
		{"task", object{"hostStoreId": "tasks", "taskId": "../state"}, errTaskInvalid},
		{"task", object{"hostStoreId": "other", "taskId": "one"}, errTaskStore},
		{"taskSource", object{"hostStoreId": "tasks", "taskId": "one", "hostExecutionId": "run", "sourceRef": "a/../../state"}, errTaskInvalid},
	} {
		if value, err := c.Companion(t.Context(), tc.op, tc.p); err != tc.want || value != nil {
			t.Fatal(tc.op, err)
		}
	}
	c.paired = true
	if _, err := c.Companion(t.Context(), "taskCapabilities", nil); err != errTaskUnavailable {
		t.Fatal("paired connection reached owner-only channel")
	}
}

func TestCompanionTaskArtifacts(t *testing.T) {
	const raw = "PK\x03\x04\x00\xff"
	sum := sha256.Sum256([]byte(raw))
	hash := hex.EncodeToString(sum[:])
	artifact := object{"artifactId": "book", "relativePath": "结果.xlsx", "stepKey": "writeSheet", "mediaType": workbookType, "size": len(raw), "sha256": hash}
	var changed atomic.Bool
	var downloads atomic.Int32
	c := taskHost(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Query().Get("hostStoreId") != "tasks" {
			t.Error("wrong task store or write")
		}
		switch r.URL.Path {
		case taskPath + "/one":
			var doc object
			if json.Unmarshal([]byte(taskReceipt), &doc) != nil {
				t.Error("invalid fixture")
			}
			doc["kind"], doc["artifacts"] = receiptTask, []object{artifact}
			json.NewEncoder(w).Encode(doc)
		case taskPath + "/one/artifacts/text":
			io.WriteString(w, `{"v":1,"hostStoreId":"tasks","taskId":"one","hostExecutionId":"run","artifactId":"text","mediaType":"text/markdown","status":"available","content":"# 待办","reason":null}`)
		case taskPath + "/one/artifacts/book/content":
			downloads.Add(1)
			if len(r.URL.Query()) != 2 || r.URL.Query().Get("hostExecutionId") != "run" {
				t.Error("workbook execution lost")
			}
			w.Header().Set("Content-Type", workbookType)
			if changed.Load() {
				io.WriteString(w, strings.Repeat("0", len(raw)))
				return
			}
			io.WriteString(w, raw)
		default:
			t.Error("unexpected endpoint")
		}
	})
	body := object{"hostStoreId": "tasks", "taskId": "one", "hostExecutionId": "run", "artifactId": "text"}
	if v, err := c.Companion(t.Context(), "taskArtifact", body); err != nil || v["content"] != "# 待办" {
		t.Fatal("missing artifact", err)
	}
	body["hostExecutionId"] = "other"
	if v, err := c.Companion(t.Context(), "taskArtifact", body); err != errTaskExecution || v != nil {
		t.Fatal("foreign artifact released")
	}
	body["hostExecutionId"] = "run"
	body["artifact"] = artifact
	if v, err := c.Companion(t.Context(), "taskWorkbook", body); err != nil || v["relativePath"] != "结果.xlsx" || string(v["content"].([]byte)) != raw {
		t.Fatal("binary content mismatch", err)
	}
	for key, value := range (object{"size": len(raw) + 1, "sha256": strings.Repeat("0", 64), "artifactId": "../elsewhere", "relativePath": "other.xlsx", "mediaType": "text/plain"}) {
		input := maps.Clone(artifact)
		input[key] = value
		body["artifact"] = input
		if v, err := c.Companion(t.Context(), "taskWorkbook", body); err == nil || v != nil {
			t.Fatal("invalid workbook released", key)
		}
	}
	if downloads.Load() != 1 {
		t.Fatal("downloaded an unlisted workbook")
	}
	changed.Store(true)
	body["artifact"] = artifact
	if v, err := c.Companion(t.Context(), "taskWorkbook", body); err != errProtocol || v != nil {
		t.Fatal("returned altered bytes")
	}
}
