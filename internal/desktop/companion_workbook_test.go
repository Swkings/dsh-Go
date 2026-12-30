package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCompanionWorkbook(t *testing.T) {
	const (
		folder   = "/dsh-go/v1/companion/tasks/one"
		media    = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		original = "workbook fixture"
		filename = "票据.xlsx"
	)
	artifact := map[string]any{
		"artifactId": "sheet", "relativePath": filename, "mediaType": media, "size": len(original),
		"sha256": fmt.Sprintf("%x", sha256.Sum256([]byte(original))), "taskRev": 1, "stepKey": "writeSheet",
	}
	s := New(nil)
	defer s.ServiceShutdown()
	generation := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Query().Get("hostStoreId") != "tasks" {
			t.Error("wrong task request")
		}
		switch r.URL.Path {
		case folder:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{
				"v": 1, "hostStoreId": "tasks", "taskId": "one", "hostExecutionId": "run",
				"taskRev": 1, "runnerReceiptSeq": 2, "kind": "host.receipts_to_sheet", "state": "done",
				"steps": []any{}, "artifacts": []any{artifact},
			})
		case folder + "/artifacts/sheet/content":
			if r.URL.Query().Get("hostExecutionId") != "run" {
				t.Error("wrong task execution")
			}
			w.Header().Set("Content-Type", media)
			fmt.Fprint(w, original)
		default:
			t.Error("unknown workbook endpoint")
			w.WriteHeader(404)
		}
	})
	data := map[string]any{
		"connection": generation, "taskId": "one", "hostExecutionId": "run", "hostStoreId": "tasks", "artifact": artifact,
	}
	if result, err := s.Companion(t.Context(), "taskWorkbook", data); err == nil || result != nil {
		t.Fatal("raw content was accessible through Wails")
	}
	output := filepath.Join(t.TempDir(), filename)
	var calls int
	s.exportFile = func(name string, write func(string) error) (bool, error) {
		calls++
		if name != filename {
			t.Fatal("original workbook name lost")
		}
		if calls == 1 {
			return false, nil
		}
		return true, write(output)
	}
	for _, save := range []bool{false, true} {
		result, err := s.Companion(t.Context(), "exportTaskWorkbook", data)
		if err != nil || !reflect.DeepEqual(result, map[string]bool{"saved": save}) {
			t.Fatal("unexpected export receipt", err)
		}
		got, err := os.ReadFile(output)
		if !save && !errors.Is(err, os.ErrNotExist) || save && (err != nil || string(got) != original) {
			t.Fatal("wrong workbook on disk")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Companion(ctx, "exportTaskWorkbook", data); err == nil {
		t.Fatal("cancelled export succeeded")
	}
	data["connection"] = "older"
	if _, err := s.Companion(t.Context(), "exportTaskWorkbook", data); !errors.Is(err, companionChanged) || calls != 2 {
		t.Fatal("stale operation opened export dialog")
	}
}
