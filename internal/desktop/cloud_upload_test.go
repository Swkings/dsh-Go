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
	done chan struct{}
	name string
	data []byte
}

func (p *pickerPeer) Done() <-chan struct{}      { return p.done }
func (p *pickerPeer) Has(capability string) bool { return capability == remote.WorkspaceUpload }
func (p *pickerPeer) Call(_ context.Context, method string, m map[string]any) (any, error) {
	if m["sessionId"] != "session" {
		return nil, errors.New("wrong session")
	}
	switch method {
	case "workspace.upload.open":
		p.name = m["name"].(string)
		return map[string]any{"uploadId": m["uploadId"], "chunkBytes": float64(2)}, nil
	case "workspace.upload.chunk":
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

func TestCloudUploadSelection(t *testing.T) {
	ctx := t.Context()
	peer := &pickerPeer{done: make(chan struct{})}
	link := transfer.Link{RPC: peer, Peer: transfer.Peer{Server: "https://server.test", HostID: "fixture", DeviceID: "device", Fingerprint: "fixture"}}
	path := filepath.Join(t.TempDir(), "报告.txt")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	pick := func() (string, error) { return path, nil }
	never := func() (string, error) { t.Fatal("picker opened for wrong host"); return "", nil }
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
	if _, err := uploadPicked(ctx, link, link.ID(), "session", func() (string, error) { return "", errors.New(path) }, current, nil); err == nil || err.Error() != "UPLOAD_PICKER_FAILED" {
		t.Fatal("picker error was not sanitized")
	}
	if file, err := uploadPicked(ctx, link, link.ID(), "session", func() (string, error) { return "", nil }, current, nil); err != nil || file != nil {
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
