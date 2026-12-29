package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func TestArtifactScopedPreviewAndSave(t *testing.T) {
	type object = map[string]any
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	var calls, reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		calls.Add(1)
		var request struct {
			RPCID   string
			Method  string
			Payload struct{ Args object }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			return
		}
		args := request.Payload.Args
		result := object{"ok": true}
		if request.Method == "session/page" {
			page := args["request"].(object)
			if page["address"].(object)["sessionId"] != "s" {
				t.Error("foreign page")
			}
			value := object{"records": []any{}}
			if page["throughSeq"] == float64(2) || page["beforeSeq"] == float64(3) {
				var files []object
				for _, p := range []string{"doc.md", "secret.txt", "image.png", "bad.png", "pending.txt", "denied.txt"} {
					files = append(files, object{"path": p})
				}
				value["records"] = []any{
					object{"event": object{"type": "turn/start", "seq": 0, "data": object{"turn": 1}}},
					object{"event": object{"type": "deliverables/presented", "seq": 1, "data": object{"turn": 1, "callId": "a", "files": files}}},
					object{"event": object{"type": "turn/end", "seq": 2, "data": object{"turn": 1}}},
				}
			}
			result["value"] = value
		} else {
			reads.Add(1)
			if args["workspaceFileScopeId"] != "s" {
				t.Error("foreign file")
			}
			switch request.Method {
			case "workspaceFiles/read":
				if args["range"].(object)["limit"] != float64(500) {
					t.Error("unbounded text")
				}
				switch args["path"] {
				case "/ws/doc.md":
					result["value"] = object{"text": "<script>raw</script>", "eof": false}
				case "/ws/secret.txt":
					result["value"] = object{"text": "token=synthetic", "eof": true}
				case "/ws/denied.txt":
					result = object{"ok": false, "error": object{"code": "gateway/forbidden", "message": "private details"}}
				case "/ws/pending.txt":
					close(started)
					select {
					case <-r.Context().Done():
					case <-ctx.Done():
					}
					return
				default:
					t.Error("unrecognized text")
				}
			case "workspaceFiles/readBytes":
				data := "SGk="
				if args["path"] == "/ws/image.png" {
					data = "iVBORw0KGgo="
				}
				result["value"] = object{"data": data, "version": "1", "eof": true}
			default:
				t.Error("unrecognized RPC")
			}
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": request.RPCID, "result": result})
	}))
	defer server.Close()
	c, err := dsh.Login(ctx, server.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	s := New(nil)
	defer s.ServiceShutdown()
	s.replace(c, nil, "")
	st := &stream{ctx: ctx, cancel: cancel}
	s.streams["chat"] = st
	old := s.updateChatScope(st, "s", "snapshot")
	scope := s.updateChatScope(st, "s", "snapshot", "/ws")
	const doc = "/ws/doc.md"
	if _, err = s.PreviewArtifact(ctx, "s", old, 2, doc); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted old scope")
	}
	if _, err = s.DownloadArtifact(ctx, "other", scope, 2, doc); !errors.Is(err, errDisconnected) || calls.Load() != 0 {
		t.Fatal("accepted other chat")
	}
	p, err := s.History(ctx, "s", 3)
	if err != nil || len(p.Artifacts) != 1 || p.Artifacts[0].Files[0].Path != doc || reads.Load() != 0 {
		t.Fatal("history read bytes or lost relative path", err)
	}
	if _, err = s.PreviewArtifact(ctx, "s", scope, 2, "/ws/absent"); !errors.Is(err, errArtifactUnavailable) {
		t.Fatal("unlisted path")
	}
	if _, err = s.DownloadArtifact(ctx, "s", scope, 1, doc); !errors.Is(err, errArtifactUnavailable) || reads.Load() != 0 {
		t.Fatal("wrong turn")
	}
	preview, err := s.PreviewArtifact(ctx, "s", scope, 2, doc)
	if err != nil || !preview.Partial || preview.Text != "<script>raw</script>" {
		t.Fatal("text", err)
	}
	image, err := s.PreviewArtifact(ctx, "s", scope, 2, "/ws/image.png")
	if err != nil || !strings.HasPrefix(image.Image, "data:image/png;base64,") {
		t.Fatal("image", err)
	}
	for _, p := range []string{"/ws/bad.png", "/ws/secret.txt", "/ws/denied.txt"} {
		value, err := s.PreviewArtifact(ctx, "s", scope, 2, p)
		if value != (ArtifactPreview{}) || (!errors.Is(err, errArtifactPrivate) && !errors.Is(err, errArtifactUnavailable)) {
			t.Fatal("unsafe preview or raw error")
		}
	}
	target := filepath.Join(t.TempDir(), "chosen")
	s.exportFile = func(name string, write func(string) error) (bool, error) {
		if name != "doc.md" {
			t.Fatal("wrong basename")
		}
		return true, write(target)
	}
	saved, err := s.DownloadArtifact(ctx, "s", scope, 2, doc)
	b, readErr := os.ReadFile(target)
	if !saved || err != nil || readErr != nil || string(b) != "Hi" {
		t.Fatal("save failed", err)
	}
	before := reads.Load()
	s.exportFile = func(string, func(string) error) (bool, error) { return false, nil }
	if saved, err = s.DownloadArtifact(ctx, "s", scope, 2, doc); saved || err != nil || reads.Load() != before {
		t.Fatal("cancellation read bytes")
	}
	done := make(chan error, 1)
	go func() { _, err := s.PreviewArtifact(ctx, "s", scope, 2, "/ws/pending.txt"); done <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("preview did not start")
	}
	s.updateChatScope(st, "s", "reset")
	if err = <-done; !errors.Is(err, errDisconnected) {
		t.Fatal("preview survived reconnect")
	}
}
