package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/transfer"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/google/uuid"
)

type uploadPeer struct {
	done      chan struct{}
	aborted   chan object
	supported bool
	methods   []string
	id        string
	session   string
	name      string
	received  []byte
	chunk     int
	mutate    func(string, object) (any, error)
}

func newUploadPeer() *uploadPeer {
	return &uploadPeer{done: make(chan struct{}), aborted: make(chan object, 1), supported: true, chunk: 64 << 10}
}
func (p *uploadPeer) Done() <-chan struct{} { return p.done }
func (p *uploadPeer) Has(name string) bool  { return name == WorkspaceUpload && p.supported }
func (p *uploadPeer) link() transfer.Link   { return transfer.Link{RPC: p} }
func (p *uploadPeer) Call(ctx context.Context, method string, m object) (any, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	switch method {
	case "workspace.upload.abort":
		p.aborted <- m
		return nil, errors.New("cleanup failed")
	case "workspace.upload.open":
		p.id = str(m["uploadId"])
		p.session = str(m["sessionId"])
	}
	if p.id == "" || m["uploadId"] != p.id || m["sessionId"] != p.session {
		return nil, errors.New("bad transfer scope")
	}
	p.methods = append(p.methods, method)
	if p.mutate != nil {
		if reply, err := p.mutate(method, m); err != nil || reply != nil {
			return reply, err
		}
	}
	switch method {
	case "workspace.upload.open":
		id, err := uuid.Parse(p.id)
		if err != nil || id.Version() != 7 || len(m) != 4 {
			return nil, errors.New("bad open")
		}
		if p.name == "" {
			p.name = str(m["name"])
		}
		return object{"uploadId": p.id, "chunkBytes": float64(p.chunk)}, nil
	case "workspace.upload.chunk":
		data, err := base64.StdEncoding.Strict().DecodeString(str(m["data"]))
		if err != nil || len(m) != 4 || m["offset"] != int64(len(p.received)) || len(data) > p.chunk {
			return nil, errors.New("bad chunk")
		}
		p.received = append(p.received, data...)
		return object{"uploadId": p.id, "receivedBytes": float64(len(p.received))}, nil
	case "workspace.upload.commit":
		if len(m) != 2 {
			return nil, errors.New("bad publication")
		}
		return object{"name": p.name, "path": "./" + p.name, "bytes": float64(len(p.received))}, nil
	}
	return nil, errors.New("unexpected method")
}

func (p *uploadPeer) waitAbort(t *testing.T) {
	t.Helper()
	select {
	case scope := <-p.aborted:
		if len(scope) != 2 || scope["sessionId"] != p.session || scope["uploadId"] != p.id {
			t.Fatal("wrong cleanup scope")
		}
	case <-time.After(time.Second):
		t.Fatal("missing upload.abort")
	}
}

func TestWorkspaceUpload(t *testing.T) {
	for _, chunk := range []int{1, 32 << 10, 64 << 10} {
		p := newUploadPeer()
		p.chunk = chunk
		p.name = strings.Repeat("a", 216) + " (9999).txt"
		data := make([]byte, 2*chunk+1)
		for i := range data {
			data[i] = byte(i)
		}
		var offsets []int64
		result, err := UploadWorkspace(t.Context(), p.link(), "session", strings.Repeat("a", 216)+".txt", int64(len(data)), bytes.NewReader(data), func(n int64, committing bool) {
			if !committing {
				offsets = append(offsets, n)
			}
		})
		if err != nil || result.Name != p.name || result.Path != "./"+p.name || result.Bytes != int64(len(data)) || !bytes.Equal(data, p.received) {
			t.Fatal("transfer integrity", err)
		}
		if !slices.Equal(offsets, []int64{int64(chunk), int64(2 * chunk), int64(len(data))}) || len(p.methods) != 5 {
			t.Fatal("incorrect progress", offsets)
		}
	}
	p := newUploadPeer()
	if _, err := UploadWorkspace(t.Context(), p.link(), "session", "empty", 0, nil, nil); err != nil || len(p.methods) != 2 {
		t.Fatal("empty file", err)
	}
}

func TestWorkspaceUploadValidation(t *testing.T) {
	p := newUploadPeer()
	ctx := t.Context()
	for _, name := range []string{"", ".", "..", "../bad", "x/part", "C:\\Temp\\file", "a\\b", "x\x00", "a\x1f", "a\x7f", "a:b", "a?b", "a|b", "x*", "x<", "x>", "trailing.", "space ", "CON", "PrN", "aux.ext", "NUL", "lpt9.log", "COM1", ".dsh-upload-1", strings.Repeat("é", 111)} {
		if _, err := UploadWorkspace(ctx, p.link(), "session", name, 1, nil, nil); err == nil || err.Error() != "UPLOAD_INVALID_NAME" {
			t.Error("unsafe basename accepted")
		}
	}
	for _, session := range []string{"", strings.Repeat("a", 513), strings.Repeat("🐳", 257)} {
		if _, err := UploadWorkspace(ctx, p.link(), session, "safe", 1, nil, nil); err == nil {
			t.Error("bad session accepted")
		}
	}
	if _, err := UploadWorkspace(ctx, p.link(), "session", "safe", 1<<30+1, nil, nil); err == nil {
		t.Error("oversized upload admitted")
	}
	p.supported = false
	if _, err := UploadWorkspace(ctx, p.link(), "session", "safe", 1, nil, nil); !errors.Is(err, ErrUploadUnsupported) {
		t.Error("old host")
	}
	p.supported = true
	close(p.done)
	if _, err := UploadWorkspace(ctx, p.link(), "session", "safe", 1, nil, nil); !errors.Is(err, ErrUploadUnsupported) {
		t.Error("closed host")
	}
	if len(p.methods) != 0 {
		t.Fatal("validation should precede RPCs")
	}
}

func TestWorkspaceUploadFailure(t *testing.T) {
	for _, stage := range []string{"open", "chunk", "commit"} {
		for _, problem := range []string{"lost", "refused", "cancel", "closed", "invalid"} {
			t.Run(stage+"-"+problem, func(t *testing.T) {
				p := newUploadPeer()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				failed := "workspace.upload." + stage
				p.mutate = func(method string, m object) (any, error) {
					if method != failed {
						return nil, nil
					}
					switch problem {
					case "lost":
						return nil, context.DeadlineExceeded
					case "refused":
						return nil, &wire.Error{Code: "UPLOAD_LIMIT", Remote: true, Retryable: true}
					case "cancel":
						cancel()
					case "closed":
						close(p.done)
					case "invalid":
						switch stage {
						case "open":
							return object{"uploadId": p.id, "chunkBytes": float64(65537)}, nil
						case "chunk":
							return object{"uploadId": p.id, "receivedBytes": float64(4)}, nil
						case "commit":
							return object{"name": "a", "bytes": float64(3), "path": "../a"}, nil
						}
					}
					return object{}, nil
				}
				file, err := UploadWorkspace(ctx, p.link(), "test", "a", 3, strings.NewReader("abc"), nil)
				if file != nil || err == nil {
					t.Fatal("invalid result was published")
				}
				if problem == "refused" && err.Error() != "UPLOAD_LIMIT" {
					t.Fatal("lost Host refusal", err)
				}
				if stage == "commit" && problem != "refused" && !errors.Is(err, ErrUploadUnknown) {
					t.Fatal("ambiguous commit not reported", err)
				}
				p.waitAbort(t)
				expected := []string{"workspace.upload.open", "workspace.upload.chunk", "workspace.upload.commit"}
				if !slices.Equal(p.methods, expected[:slices.Index(expected, failed)+1]) {
					t.Fatal("mutating operation repeated or continued", p.methods)
				}
			})
		}
	}
}

func TestWorkspaceUploadLimitBeforeRead(t *testing.T) {
	p := newUploadPeer()
	p.mutate = func(_ string, m object) (any, error) {
		if m["totalBytes"] != int64(1<<30) {
			t.Fatal("wrong length")
		}
		return nil, &wire.Error{Code: "UPLOAD_LIMIT", Remote: true}
	}
	if _, err := UploadWorkspace(t.Context(), p.link(), "s", "file.bin", 1<<30, nil, nil); err == nil || err.Error() != "UPLOAD_LIMIT" {
		t.Fatal(err)
	}
	p.waitAbort(t)
}
