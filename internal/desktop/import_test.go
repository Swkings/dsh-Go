package desktop

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func importFixture(t *testing.T) []byte {
	t.Helper()
	var fixture bytes.Buffer
	z := zip.NewWriter(&fixture)
	entry, err := z.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(entry, `{"export_format_version":3}`); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return fixture.Bytes()
}

func TestEngineImportDeepSeek(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s := New(func(string, any) {})
	defer s.ServiceShutdown()
	if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
		t.Fatal(err)
	}
	type object = map[string]any
	view, err := s.Tool(ctx, "workspace/create", object{"request": object{"path": t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	id := view.(object)["workspace"].(object)["workspaceId"].(string)
	path := filepath.Join(t.TempDir(), "history.zip")
	if err := os.WriteFile(path, importFixture(t), 0600); err != nil {
		t.Fatal(err)
	}
	// A valid ZIP passes local checks. The Host alone validates the export schema.
	result, err := s.importDeepSeek(ctx, "job", id, "en", false, func() (string, error) { return path, nil })
	if result != nil || err == nil || err.Error() != "deepseekChatImport/missing-index" {
		t.Fatal("expected the Host to reject the incomplete export")
	}
}

func TestImportDeepSeek(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, data []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	fixture := importFixture(t)
	file := write("合成历史 1.zip", fixture)
	invalid := write("fake.zip", []byte("PK\x03\x04not a ZIP"))
	const prefix = "deepseekChatImport/"
	type object = map[string]any
	for _, tc := range []struct {
		name, path string
		limit      any
		check      bool
		request    string
		reason     string
		want       string
	}{
		{name: "dismiss"},
		{name: "cancel", path: file, want: context.Canceled.Error()},
		{name: "picker error", want: prefix + "unreadable-archive"},
		{name: "missing", path: filepath.Join(dir, "missing"), want: prefix + "unreadable-archive"},
		{name: "directory", path: dir, want: prefix + "unreadable-archive"},
		{name: "wrong type", path: invalid, limit: int64(5) << 30, check: true, want: prefix + "invalid-archive"},
		{name: "oversized", path: file, limit: len(fixture) - 1, check: true, want: prefix + "too-large"},
		{name: "missing limit", path: file, check: true, want: prefix + "unsupported"},
		{name: "non-numeric", path: file, limit: "1000", check: true, want: prefix + "unsupported"},
		{name: "fraction", path: file, limit: 5000.25, check: true, want: prefix + "unsupported"},
		{name: "refused", path: file, check: true, want: prefix + "unsupported"},
		{name: "exact size", path: file, limit: len(fixture), check: true, request: "archive"},
		{name: "host refusal", path: file, limit: int64(5) << 30, check: true, request: "archive", reason: "missing-index", want: prefix + "missing-index"},
		{name: "account", request: "account"},
		{name: "unknown failure", request: "account", reason: "private data", want: prefix + "interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var checked, sent atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/":
					http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
					w.WriteHeader(http.StatusSeeOther)
					return
				case "/api/deepseekChatImport/limits":
					var rpc struct {
						RPCID   string `json:"rpcId"`
						Payload struct{ Args object }
					}
					if checked.Swap(true) || !tc.check || json.NewDecoder(r.Body).Decode(&rpc) != nil || len(rpc.Payload.Args) > 0 {
						t.Error("unexpected import limits request")
						return
					}
					result := object{"ok": true, "value": object{"maxUploadBytes": tc.limit}}
					if tc.name == "refused" {
						result = object{"ok": false, "error": object{"code": "gateway/forbidden", "message": "private host data"}}
					}
					json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": rpc.RPCID, "result": result})
					return
				}
				if tc.request == "" || r.URL.Path != "/api/deepseek-chat-import/"+tc.request || sent.Swap(true) {
					t.Error("unexpected or repeated import")
					return
				}
				if tc.request == "archive" {
					body, err := io.ReadAll(r.Body)
					if err != nil || !checked.Load() || r.URL.Query().Get("workspaceId") != "workspace" ||
						r.ContentLength != int64(len(fixture)) || !bytes.Equal(body, fixture) {
						t.Error("archive changed or was sent before checking limits")
					}
				} else {
					var body object
					if json.NewDecoder(r.Body).Decode(&body) != nil || body["workspaceId"] != "workspace" || body["client"] == nil {
						t.Error("account metadata missing")
					}
				}
				w.Header().Set("Content-Type", "application/x-ndjson")
				if tc.reason != "" {
					json.NewEncoder(w).Encode(object{"type": "outcome", "outcome": object{"ok": false,
						"error": object{"reason": tc.reason, "message": "private host data"}}})
					return
				}
				io.WriteString(w, "{\"type\":\"progress\",\"done\":1,\"total\":1}\n")
				json.NewEncoder(w).Encode(object{"type": "outcome", "outcome": object{"ok": true, "value": object{
					"workspaceId": "workspace", "workspacePath": dir, "conversationCount": 1,
					"sessionIds": []string{"new"}, "skipped": []any{}, "omittedByLimit": 0,
				}}})
			}))
			defer server.Close()
			var progress bool
			s := New(func(name string, data any) {
				progress = name == "import:job" && data.(object)["type"] == "progress"
			})
			defer s.ServiceShutdown()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if _, err := s.Connect(ctx, server.URL+"/?token=fixture"); err != nil {
				t.Fatal(err)
			}
			var result object
			var err error
			if tc.request == "account" {
				result, err = s.ImportDeepSeek(ctx, "job", "workspace", "zh", true)
			} else {
				result, err = s.importDeepSeek(ctx, "job", "workspace", "zh", false, func() (string, error) {
					if tc.name == "cancel" {
						cancel()
					}
					if tc.name == "picker error" {
						return "", errors.New("private picker data")
					}
					return tc.path, nil
				})
			}
			if checked.Load() != tc.check || sent.Load() != (tc.request != "") {
				t.Fatal("unexpected network activity")
			}
			if tc.want != "" {
				if err == nil || err.Error() != tc.want || result != nil {
					t.Fatal("expected stable error", tc.want)
				}
			} else if err != nil || (tc.request != "") != (result != nil) || progress != (tc.request != "") {
				t.Fatal("incorrect cancellation or import outcome")
			}
		})
	}
}
