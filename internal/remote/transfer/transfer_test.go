package transfer

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type memoryKey struct{ value []byte }

func (k *memoryKey) Read() ([]byte, error) { return k.value, nil }
func (k *memoryKey) Write(b []byte) error  { k.value = slices.Clone(b); return nil }
func (k *memoryKey) Delete() error         { k.value = nil; return nil }

type peerRPC struct {
	t              *testing.T
	done           chan struct{}
	unsupported    string
	calls          []string
	data, uploaded []byte
	digest         string
	scope          object
	batch, request string
	reply          func(string, object) (any, error)
}

func (f *peerRPC) Has(c string) bool     { return c != f.unsupported }
func (f *peerRPC) Done() <-chan struct{} { return f.done }
func (f *peerRPC) Call(ctx context.Context, m string, p object) (any, error) {
	f.t.Helper()
	if !strings.HasPrefix(m, "session.transfer.") {
		f.t.Fatal("incorrect method namespace")
	}
	method := strings.TrimPrefix(m, "session.transfer.")
	f.calls = append(f.calls, method)
	if ctx.Err() != nil {
		f.t.Fatal("cleanup received cancelled context")
	}
	if f.reply != nil {
		return f.reply(method, p)
	}
	return f.normal(method, p)
}

func (f *peerRPC) normal(method string, p object) (any, error) {
	f.t.Helper()
	switch method {
	case "export.open":
		f.scope = p["scope"].(object)
		return object{"handle": "read", "chunkBytes": float64(9), "sessions": []any{object{"sessionId": "one", "throughSeq": float64(42)}}}, nil
	case "export.read":
		if p["handle"] != "read" || p["sessionId"] != "one" {
			f.t.Fatal("wrong source")
		}
		start := p["offset"].(int)
		end := min(start+9, len(f.data))
		out := object{"offset": start, "data": base64.StdEncoding.EncodeToString(f.data[start:end])}
		if end == len(f.data) {
			out["totalBytes"] = end
			out["sha256"] = f.digest
		}
		return out, nil
	case "export.close", "import.abort":
		return nil, nil
	case "import.open":
		if p["workspaceId"] != "destination" || p["sourceSessionId"] != "one" || p["formatVersion"] != 1 {
			f.t.Fatal("bad import arguments")
		}
		f.batch = p["batchId"].(string)
		f.uploaded = nil
		return object{"handle": "write", "chunkBytes": 7, "maxBytes": maxSnapshot}, nil
	case "import.chunk":
		if p["offset"] != len(f.uploaded) || p["handle"] != "write" {
			f.t.Fatal("noncontiguous import")
		}
		chunk, err := base64.StdEncoding.Strict().DecodeString(p["data"].(string))
		if err != nil || len(chunk) > 7 {
			f.t.Fatal("incorrect upload encoding")
		}
		f.uploaded = append(f.uploaded, chunk...)
		return object{"receivedBytes": len(f.uploaded)}, nil
	case "import.commit":
		if !bytes.Equal(f.uploaded, f.data) || p["totalBytes"] != int64(len(f.data)) || p["sha256"] != f.digest {
			f.t.Fatal("uploaded data differs")
		}
		f.request = p["requestId"].(string)
		return object{"sessionId": "restored", "workspaceAttached": false}, nil
	case "import.status":
		if p["requestId"] != f.request || p["batchId"] != f.batch {
			f.t.Fatal("wrong import request")
		}
		return object{"status": "completed", "sessionId": "restored", "workspaceAttached": true}, nil
	default:
		f.t.Fatal("unknown method")
	}
	return nil, nil
}

func fixture(t *testing.T) (*Store, Link, *peerRPC) {
	t.Helper()
	store, err := Open(t.TempDir(), new(memoryKey))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	_, _ = z.Write([]byte("private conversation"))
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(buf.Bytes())
	f := &peerRPC{t: t, done: make(chan struct{}), data: buf.Bytes(), digest: hex.EncodeToString(hash[:])}
	return store, Link{RPC: f, Peer: Peer{"https://example.invalid", "host", "private name", "fingerprint", "device"}}, f
}

func exported(t *testing.T, s *Store, l Link) Backup {
	t.Helper()
	sel := Selection{WorkspaceID: "workspace", SessionID: "one", Titles: map[string]string{"one": "private heading"}}
	closeFailed, err := s.Export(t.Context(), l, sel, func(n int) {
		if n != 1 {
			t.Fatal("incorrect progress")
		}
	})
	if err != nil || closeFailed {
		t.Fatalf("export: %v", err)
	}
	return s.Backups[0]
}

func TestDartV1LocalTimestampAndPendingRestore(t *testing.T) {
	dir := t.TempDir()
	rawKey := make([]byte, 32)
	rand.Read(rawKey)
	keys := &memoryKey{[]byte(base64.StdEncoding.EncodeToString(rawKey))}
	block, _ := aes.NewCipher(rawKey)
	box, _ := cipher.NewGCM(block)
	nonce := make([]byte, 12)
	rand.Read(nonce)
	// Dart's toIso8601String() omits a time zone for local timestamps.
	legacy := []byte(`{"version":1,"backups":[{
		"id":"00000000000000000000000000000001","formatVersion":1,"title":"项目",
		"createdAt":"2026-11-19T12:30:00.123456","throughSeq":42,
		"source":{"server":"example.invalid","hostId":"host","deviceId":"device","hostName":"电脑","fingerprint":"fp"}
	}],"restores":[{
		"backupId":"00000000000000000000000000000001","batchId":"batch","requestId":"request",
		"target":{"server":"https://example.invalid","hostId":"host","deviceId":"device","hostName":"电脑","fingerprint":"ABCD EF01 2345"},
		"sessionId":null,"workspaceAttached":null,"partialSessionId":"partial"
	}]}`)
	sealed := append(nonce, box.Seal(nil, nonce, legacy, nil)...)
	if err := os.WriteFile(filepath.Join(dir, "catalog.enc"), sealed, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir, keys)
	if err != nil || len(s.Backups) != 1 || len(s.Restores) != 1 {
		t.Fatalf("Dart v1 catalog: %v", err)
	}
	b, r := s.Backups[0], s.Restores[0]
	if b.CreatedAt.Hour() != 12 || b.CreatedAt.Nanosecond() != 123456000 || b.Source.HostName != "电脑" || b.Title != "项目" || b.Through != 42 {
		t.Fatal("legacy fields lost")
	}
	if r.SessionID != "" || r.PartialID != "partial" || r.RequestID != "request" || r.BackupID != b.ID {
		t.Fatal("partial history was marked complete")
	}
	f := &peerRPC{t: t, done: make(chan struct{}), batch: r.BatchID, request: r.RequestID}
	link := Link{RPC: f, Peer: Peer{"https://example.invalid", "host", "Renamed", "ABCDEF012345", "another"}}
	if _, err := s.Restore(t.Context(), link, b.ID, "destination", "", func() {}); err != ErrReview {
		t.Fatal("a device change allowed a duplicate import")
	}
	if _, err := s.Check(t.Context(), link, r.RequestID); err != ErrWrongPeer {
		t.Fatal("wrong device queried a legacy import")
	}
	link.DeviceID = "device"
	for _, fp := range []string{"ABCDEF012346", "ABCD EF012 345", "ABCDEF0123456789"} {
		other := link
		other.Fingerprint = fp
		if _, err := s.Check(t.Context(), other, r.RequestID); err != ErrWrongPeer {
			t.Fatal("wrong host queried a legacy import")
		}
	}
	if len(f.calls) != 0 {
		t.Fatal("unexpected RPC before identity confirmation")
	}
	restored, err := s.Check(t.Context(), link, r.RequestID)
	if err != nil || restored.SessionID != "restored" || !slices.Equal(f.calls, []string{"import.status"}) {
		t.Fatal("legacy restore receipt was not reconciled", err)
	}
}

func TestEncryptedSnapshotsAndLostKey(t *testing.T) {
	s, l, f := fixture(t)
	b := exported(t, s, l)
	if !reflect.DeepEqual(f.scope, object{"kind": "session", "sessionId": "one"}) || b.Through != 42 {
		t.Fatal("incorrect frozen scope")
	}
	key, _ := s.keys.Read()
	rawKey, _ := base64.StdEncoding.DecodeString(string(key))
	block, _ := aes.NewCipher(rawKey)
	box, _ := cipher.NewGCM(block)
	for _, file := range []string{"catalog.enc", b.ID + ".enc"} {
		data, err := os.ReadFile(filepath.Join(s.dir, file))
		if err != nil || bytes.Contains(data, []byte("private heading")) || bytes.Contains(data, f.data) {
			t.Fatal("plaintext backup")
		}
		plain, err := box.Open(nil, data[:12], data[12:], nil)
		if err != nil {
			t.Fatal("invalid mobile GCM framing")
		}
		if file == "catalog.enc" && !json.Valid(plain) || file != "catalog.enc" && !bytes.Equal(plain, f.data) {
			t.Fatal("stored data mismatch")
		}
	}
	lost := new(memoryKey)
	if _, err := Open(s.dir, lost); err != ErrMissingKey || lost.value != nil {
		t.Fatal("silently replaced key")
	}
	if err := os.WriteFile(filepath.Join(s.dir, b.ID+".enc"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	if _, err := s.Restore(t.Context(), l, b.ID, "destination", "", func() {}); err != ErrIntegrity || len(f.calls) != 0 {
		t.Fatal("tampered upload")
	}
	if err := s.Delete(b.ID); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(s.dir, s.keys)
	if err != nil || len(reopened.Backups) > 0 {
		t.Fatal("deletion was not durable")
	}
}

func TestExportValidationAndRelease(t *testing.T) {
	for _, bad := range []object{
		{"offset": 1, "data": "AQ=="}, {"offset": 0, "data": "AR=="}, {"offset": 0, "data": "AQ==\n"},
		{"offset": 0, "data": ""}, {"offset": 0, "data": "AQ==", "totalBytes": 1},
		{"offset": 0, "data": "AQ==", "totalBytes": 1, "sha256": strings.Repeat("0", 64)},
	} {
		s, l, f := fixture(t)
		f.reply = func(m string, o object) (any, error) {
			if m == "export.read" {
				return bad, nil
			}
			return f.normal(m, o)
		}
		_, err := s.Export(t.Context(), l, Selection{WorkspaceID: "w"}, func(int) { t.Fatal("saved bad data") })
		if err == nil || f.calls[len(f.calls)-1] != "export.close" || len(s.Backups) != 0 {
			t.Fatal("invalid export was not rejected and closed")
		}
	}
	s, l, f := fixture(t)
	f.unsupported = CanExport
	if _, err := s.Export(t.Context(), l, Selection{WorkspaceID: "w"}, nil); err != ErrUnsupported || len(f.calls) != 0 {
		t.Fatal("capability gate")
	}
	close(f.done)
	if _, err := s.Export(t.Context(), l, Selection{WorkspaceID: "w"}, nil); err != ErrDisconnected {
		t.Fatal("closed connection")
	}
}

func TestPartialWorkspaceIsKept(t *testing.T) {
	s, l, f := fixture(t)
	f.reply = func(m string, p object) (any, error) {
		if m == "export.read" && p["sessionId"] == "two" {
			return nil, errors.New("interrupted")
		}
		v, err := f.normal(m, p)
		if m == "export.open" {
			a := v.(object)
			a["sessions"] = append(a["sessions"].([]any), object{"sessionId": "two", "throughSeq": -1})
		}
		if m == "export.close" {
			return nil, errors.New("disconnected")
		}
		return v, err
	}
	failed, err := s.Export(t.Context(), l, Selection{WorkspaceID: "src"}, func(int) {})
	if !failed || err == nil || !reflect.DeepEqual(f.scope, object{"kind": "workspace", "workspaceId": "src"}) {
		t.Fatal("partial export lost")
	}
	s, err = Open(s.dir, s.keys)
	if err != nil || len(s.Backups) != 1 || s.Backups[0].SessionID != "one" {
		t.Fatal("earlier verified snapshot not retained")
	}
}

func TestUnknownCommitNeverReplayed(t *testing.T) {
	s, l, f := fixture(t)
	b := exported(t, s, l)
	f.reply = func(m string, p object) (any, error) {
		v, err := f.normal(m, p)
		if m == "import.commit" {
			persisted, e := Open(s.dir, s.keys)
			if e != nil || len(persisted.Restores) != 1 || persisted.Restores[0].RequestID != f.request || persisted.Restores[0].BatchID != f.batch {
				t.Fatal("commit preceded pending write")
			}
			return nil, errors.New("connection lost")
		}
		if m == "import.status" {
			return object{"status": "unknown"}, nil
		}
		return v, err
	}
	pending, err := s.Restore(t.Context(), l, b.ID, "destination", "", func() {})
	if err != ErrUnknown || slices.Contains(f.calls, "import.abort") {
		t.Fatal("ambiguous commit aborted")
	}
	s, err = Open(s.dir, s.keys)
	if err != nil {
		t.Fatal(err)
	}
	changed := l
	changed.DeviceID = "another"
	f.calls = nil
	if _, err = s.Check(t.Context(), changed, pending.RequestID); err != ErrWrongPeer {
		t.Fatal("queried with another device")
	}
	if _, err = s.Restore(t.Context(), changed, b.ID, "other", "", func() {}); err != ErrReview || len(f.calls) != 0 {
		t.Fatal("replayed pending mutation")
	}
	if _, err = s.Check(t.Context(), l, pending.RequestID); err != ErrUnknown || len(s.Restores) != 1 {
		t.Fatal("expired state was cleared")
	}
	f.reply = nil
	restored, err := s.Check(t.Context(), l, pending.RequestID)
	if err != nil || restored.SessionID != "restored" || !restored.Attached {
		t.Fatal("status not applied")
	}
	if _, err = s.Restore(t.Context(), l, b.ID, "destination", "", func() {}); err != ErrReview || slices.Contains(f.calls, "import.open") {
		t.Fatal("replayed previous confirmation")
	}
}

func TestKnownAndPartialResults(t *testing.T) {
	for _, mode := range []string{"detached", "partial", "denied", "history", "malformed", "closed"} {
		t.Run(mode, func(t *testing.T) {
			s, l, f := fixture(t)
			b := exported(t, s, l)
			f.reply = func(m string, p object) (any, error) {
				if m == "import.commit" {
					switch mode {
					case "partial":
						return nil, &wire.Error{Remote: true, Code: "SESSION_TRANSFER_WRITE_FAILED", Details: object{"sessionId": "created"}}
					case "history":
						return nil, &wire.Error{Remote: true, Code: "IMPORT_INVALID_HISTORY"}
					case "denied":
						return nil, &wire.Error{Remote: true, Code: "PERMISSION_DENIED"}
					case "closed":
						return nil, &wire.Error{Remote: true, Code: "TRANSPORT_CLOSED"}
					case "malformed":
						return object{"sessionId": "missing-flag"}, nil
					}
				}
				return f.normal(m, p)
			}
			r, err := s.Restore(t.Context(), l, b.ID, "destination", "", func() {})
			if slices.Contains(f.calls, "import.abort") {
				t.Fatal("abort after commit")
			}
			switch mode {
			case "partial":
				if err != nil || r.PartialID != "created" || r.SessionID != "" {
					t.Fatal("lost partial ID")
				}
			case "history":
				if err == nil || err.Error() != "IMPORT_INVALID_HISTORY" || len(s.Restores) != 0 {
					t.Fatal("rejected snapshot left an unresolved restore")
				}
			case "denied":
				if err == nil || len(s.Restores) != 0 {
					t.Fatal("known rejection still pending")
				}
			case "malformed", "closed":
				if err != ErrUnknown || len(s.Restores) != 1 {
					t.Fatal("invalid response not pending")
				}
			default:
				if err != nil || r.SessionID != "restored" || r.Attached {
					t.Fatal("detached result not recorded")
				}
			}
		})
	}
}

func TestFinalSaveFailureKeepsIDAndPendingRecord(t *testing.T) {
	s, link, peer := fixture(t)
	b := exported(t, s, link)
	original := s.dir
	peer.reply = func(method string, params object) (any, error) {
		if method == "import.commit" {
			// The catalog is still readable but the next write must fail.
			s.dir = filepath.Join(original, "catalog.enc")
		}
		return peer.normal(method, params)
	}
	r, err := s.Restore(t.Context(), link, b.ID, "destination", "", func() {})
	if err != ErrRecord || r.SessionID != "restored" {
		t.Fatal("lost the only copy of the result")
	}
	reopened, err := Open(original, s.keys)
	if err != nil || len(reopened.Restores) != 1 || reopened.Restores[0].SessionID != "" {
		t.Fatal("pending request lost")
	}
	peer.reply = nil
	r, err = reopened.Check(t.Context(), link, r.RequestID)
	if err != nil || r.SessionID != "restored" || !r.Attached {
		t.Fatal("could not reconcile the existing request")
	}
}

func TestPrecommitFailureAlwaysAborts(t *testing.T) {
	for _, mode := range []string{"cancel", "ack", "record", "limit"} {
		t.Run(mode, func(t *testing.T) {
			s, l, f := fixture(t)
			b := exported(t, s, l)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.reply = func(m string, p object) (any, error) {
				if mode == "ack" && m == "import.chunk" {
					return object{"receivedBytes": 3}, nil
				}
				if mode == "limit" && m == "import.open" {
					return object{"handle": "write", "chunkBytes": 4, "maxBytes": 1}, nil
				}
				return f.normal(m, p)
			}
			if mode == "record" {
				file := filepath.Join(s.dir, "catalog.enc")
				if os.Remove(file) != nil || os.Mkdir(file, 0700) != nil {
					t.Fatal("fixture")
				}
			}
			_, err := s.Restore(ctx, l, b.ID, "destination", "", func() { cancel() })
			if err == nil || slices.Contains(f.calls, "import.commit") || f.calls[len(f.calls)-1] != "import.abort" || len(s.Restores) != 0 {
				t.Fatal("failed upload was committed or left pending")
			}
		})
	}
}

type cancelOnCommit struct {
	*peerRPC
	cancel context.CancelFunc
}

func (f cancelOnCommit) Call(ctx context.Context, method string, params object) (any, error) {
	reply, err := f.peerRPC.Call(ctx, method, params)
	if method == "session.transfer.import.commit" {
		f.cancel()
		if _, ok := ctx.Deadline(); !ok {
			f.t.Fatal("commit has no RPC deadline")
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return reply, err
}

func TestCommitReceiptSurvivesPageCancellation(t *testing.T) {
	s, l, f := fixture(t)
	b := exported(t, s, l)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	l.RPC = cancelOnCommit{f, cancel}
	got, err := s.Restore(ctx, l, b.ID, "destination", "", func() {})
	if err != nil || got.SessionID != "restored" || ctx.Err() == nil || f.calls[len(f.calls)-1] != "import.commit" {
		t.Fatal("the page's cancellation discarded the original receipt", err)
	}
	reopened, err := Open(s.dir, s.keys)
	if err != nil || len(reopened.Restores) != 1 || reopened.Restores[0].SessionID != got.SessionID {
		t.Fatal("receipt not persisted", err)
	}
}
