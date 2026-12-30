package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/transfer"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

type pickerPeer struct {
	done     chan struct{}
	name     string
	data     []byte
	readOnly bool
	fail     bool
}

func (p *pickerPeer) Close() error              { return nil }
func (p *pickerPeer) Transport() string         { return "fixture" }
func (p *pickerPeer) Events() <-chan wire.Event { return nil }
func (p *pickerPeer) Done() <-chan struct{}     { return p.done }
func (p *pickerPeer) Has(capability string) bool {
	return !p.readOnly && capability == remote.WorkspaceUpload
}
func (p *pickerPeer) Call(_ context.Context, method string, m map[string]any) (any, error) {
	if method == "harness.transport.describe" {
		caps := []any{"harness.remote.v3"}
		if !p.readOnly {
			caps = append(caps, remote.WorkspaceUpload)
		}
		return map[string]any{"capabilities": caps}, nil
	}
	if m["sessionId"] != "session" {
		return nil, errors.New("wrong session")
	}
	switch method {
	case "workspace.upload.open":
		p.name = m["name"].(string)
		return map[string]any{"uploadId": m["uploadId"], "chunkBytes": float64(2)}, nil
	case "workspace.upload.chunk":
		if p.fail {
			return nil, errors.New("chunk failed")
		}
		raw, err := base64.StdEncoding.DecodeString(m["data"].(string))
		if err != nil {
			return nil, err
		}
		p.data = append(p.data, raw...)
		return map[string]any{"uploadId": m["uploadId"], "receivedBytes": float64(len(p.data))}, nil
	case "workspace.upload.commit":
		return map[string]any{"name": p.name, "path": "./" + p.name, "bytes": float64(len(p.data))}, nil
	}
	return nil, errors.New("unexpected method")
}

func TestCloudUploadStaging(t *testing.T) {
	const name = "项目 报告 🐳"
	for _, tc := range []struct{ step, want string }{
		{"unsupported", "WORKSPACE_UPLOAD_UNSUPPORTED"}, {"wrong target", "UPLOAD_HOST_CHANGED"},
		{"dismiss", ""}, {"read", "UPLOAD_READ_FAILED"}, {"size", "WORKSPACE_UPLOAD_TOO_LARGE"},
		{"cancel", "context canceled"}, {"reconnect", "UPLOAD_HOST_CHANGED"},
		{"failure", "chunk failed"}, {"success", ""},
	} {
		t.Run(tc.step, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			peer := &pickerPeer{readOnly: tc.step == "unsupported", fail: tc.step == "failure"}
			connect := func() *remote.Session {
				session, err := remote.Open(ctx, wire.Config{HostID: "fixture", HostName: "Office"}, peer)
				if err != nil {
					t.Fatal(err)
				}
				return session
			}
			s := &Service{cloudSession: connect(), emit: func(string, any) {}}
			cache := t.TempDir()
			s.imports.pick = func(pickCtx context.Context, kind string) (string, string, func(), error) {
				if pickCtx != ctx || kind != "upload" || tc.step == "unsupported" || tc.step == "wrong target" {
					t.Fatal("unexpected native picker request")
				}
				switch tc.step {
				case "dismiss":
					return "", "", nil, nil
				case "read":
					return "", "", nil, errors.New("share/read")
				case "size":
					return "", "", nil, errors.New("WORKSPACE_UPLOAD_TOO_LARGE")
				}
				path := filepath.Join(cache, "input")
				if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
					t.Fatal(err)
				}
				switch tc.step {
				case "cancel":
					cancel()
				case "reconnect":
					s.cloudSession = connect() // Same target, distinct live connection.
				}
				return path, name, func() { os.Remove(path) }, nil
			}
			target := s.CloudUploadTarget()
			id := s.cloudLink().ID()
			if peer.readOnly {
				if target != nil {
					t.Fatal("offered upload on a read-only connection")
				}
			} else if target == nil || target.ID != id || target.HostName != "Office" {
				t.Fatal("missing negotiated upload target")
			}
			if tc.step == "wrong target" {
				id = "other"
			}
			file, err := s.CloudUpload(ctx, id, "session", "request")
			if (err == nil) != (tc.want == "") || err != nil && err.Error() != tc.want {
				t.Fatal("unexpected upload error", err)
			}
			if entries, err := os.ReadDir(cache); err != nil || len(entries) != 0 {
				t.Fatal("staging file retained", err)
			}
			if tc.step == "success" {
				if file == nil || file.Name != name || file.Path != "./"+name || string(peer.data) != "test" {
					t.Fatal("lost original filename or bytes")
				}
			} else if file != nil || (tc.step != "failure" && peer.name != "") {
				t.Fatal("unauthorized upload or unexpected receipt")
			}
		})
	}
}

func TestCloudUploadSelection(t *testing.T) {
	ctx := t.Context()
	peer := &pickerPeer{done: make(chan struct{})}
	link := transfer.Link{RPC: peer, Peer: transfer.Peer{Server: "https://server.test", HostID: "fixture", DeviceID: "device", Fingerprint: "fixture"}}
	path := filepath.Join(t.TempDir(), "报告.txt")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	pick := func(context.Context, string) (string, string, func(), error) {
		return path, filepath.Base(path), nil, nil
	}
	never := func(context.Context, string) (string, string, func(), error) {
		t.Fatal("picker opened for wrong host")
		return "", "", nil, nil
	}
	current := func() bool { return true }
	if target := New(nil).CloudUploadTarget(); target != nil {
		t.Fatal("unsupported connection offered upload")
	}
	if _, err := uploadPicked(ctx, link, "unrelated", "session", never, current, nil); err == nil {
		t.Fatal("foreign target accepted")
	}
	if _, err := uploadPicked(ctx, link, link.ID(), "session", pick, func() bool { return false }, nil); err == nil {
		t.Fatal("host changed during picker")
	}
	failed := func(context.Context, string) (string, string, func(), error) { return "", "", nil, errors.New(path) }
	if _, err := uploadPicked(ctx, link, link.ID(), "session", failed, current, nil); err == nil || err.Error() != "UPLOAD_PICKER_FAILED" {
		t.Fatal("picker error was not sanitized")
	}
	cancelled := func(context.Context, string) (string, string, func(), error) { return "", "", nil, nil }
	if file, err := uploadPicked(ctx, link, link.ID(), "session", cancelled, current, nil); err != nil || file != nil {
		t.Fatal("cancellation not honored")
	}
	if peer.name != "" {
		t.Fatal("implicit upload")
	}
	var progress []int
	var committing bool
	file, err := uploadPicked(ctx, link, link.ID(), "session", pick, current, func(percent int, commit bool) {
		progress = append(progress, percent)
		committing = commit
	})
	if err != nil || file.Path != "./报告.txt" || peer.name != "报告.txt" || string(peer.data) != "test" {
		t.Fatal("unexpected publication", err)
	}
	if !slices.Equal(progress, []int{50, 100, 100}) || !committing {
		t.Fatal("wrong progress", progress)
	}
}

// The bundled HostTunnel supports workspace reads via harness.remote.v3.
// That capability alone must not enable the separate workspace.upload API.
func TestCloudUploadNegotiation(t *testing.T) {
	base, token := testengine.Start(t)
	server := wiretest.Start(t, base, token, true)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	conn, err := wire.Dial(ctx, server.Config)
	if err != nil {
		t.Fatal("connect", err)
	}
	session, err := remote.Open(ctx, server.Config, conn)
	if err != nil {
		t.Fatal("negotiate", err)
	}
	s := New(nil)
	s.replace(nil, session, "")
	defer s.ServiceShutdown()
	if !session.HasDSH {
		t.Fatal("missing DSH")
	}
	target := s.CloudUploadTarget()
	if session.Has(remote.WorkspaceUpload) {
		if target == nil || target.ID != s.cloudLink().ID() {
			t.Fatal("missing capability")
		}
		return
	}
	if target != nil {
		t.Fatal("workspace read capability enabled uploading")
	}
	if _, err = s.CloudUpload(ctx, s.cloudLink().ID(), "session", "request"); !errors.Is(err, remote.ErrUploadUnsupported) {
		t.Fatal("unsupported host opened picker")
	}
}
