package desktop

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"sync/atomic"
	"testing"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

func reviewSharedFixture(t *testing.T, s *Service, owner *mobile.OpenedFile, content []byte) (string, *os.File) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "pending-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	if _, err := f.Write(content); err != nil {
		t.Fatal(err)
	}
	part := &mobile.SharedChunk{Size: len(content), Name: "示例 #1.pdf", End: true}
	s.mu.Lock()
	s.sharedAttachments = owner
	s.reviewDocumentLocked(owner, part, f)
	s.mu.Unlock()
	return part.Handle, f
}

func sharedReconnectFixture(t *testing.T, s *Service, id string) func() {
	t.Helper()
	conn, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	owner := &mobile.OpenedFile{DocumentCount: 2}
	key, _ := reviewSharedFixture(t, s, owner, []byte("draft"))
	_, pending := reviewSharedFixture(t, s, owner, []byte("preview"))
	if err := s.KeepSharedDocuments([]string{key}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StagePromptFile(t.Context(), conn, id, promptPart(0, "ab")); err != nil {
		t.Fatal(err)
	}
	if receipt, err := s.StageSharedDocument(t.Context(), conn, id, key); err != nil || receipt == "" {
		t.Fatal("initial stage", err)
	}
	return func() {
		t.Helper()
		fresh, err := s.PromptConnection()
		if err != nil || fresh == conn {
			t.Fatal("connection did not rotate")
		}
		if _, err := pending.Stat(); !errors.Is(err, os.ErrClosed) || s.sharedAttachments != nil {
			t.Fatal("retained unconfirmed preview")
		}
		if _, err := s.StagePromptFile(t.Context(), fresh, id, promptPart(2, "cd")); !errors.Is(err, invalidPart) {
			t.Fatal("continued a partial upload across connections")
		}
		if _, err := s.StageSharedDocument(t.Context(), conn, id, key); !errors.Is(err, errDisconnected) {
			t.Fatal("allowed a stale connection to stage the document")
		}
		if _, err := s.StageSharedDocument(t.Context(), fresh, "other", key); !errors.Is(err, invalidPart) {
			t.Fatal("document lost its original chat binding")
		}
		if receipt, err := s.StageSharedDocument(t.Context(), fresh, id, key); err != nil || receipt == "" {
			t.Fatal("confirmed document did not survive reconnect", err)
		}
	}
}

func TestSharedDocumentConfirmRetryRelease(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	data := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("a"), 5<<20)...)
	var requests atomic.Int32
	conn := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		if r.URL.Path != "/api/session/uploadFileBinary" || r.URL.Query().Get("sessionId") != "chat" || r.URL.Query().Get("name") != "示例 #1.pdf" || r.ContentLength != int64(len(data)) {
			t.Error("unexpected request")
		}
		buf := make([]byte, 64<<10)
		for pos := 0; pos < len(data); {
			count := min(len(buf), len(data)-pos)
			if _, err := io.ReadFull(r.Body, buf[:count]); err != nil || !bytes.Equal(buf[:count], data[pos:pos+count]) {
				t.Error("file changed across send")
				return
			}
			pos += count
		}
		if n == 1 {
			io.WriteString(w, `{"ok":true,"value":{}}`)
			return
		}
		io.WriteString(w, `{"ok":true,"value":{"receiptId":"local-test"}}`)
	})
	owner := &mobile.OpenedFile{DocumentCount: 2}
	selected, first := reviewSharedFixture(t, s, owner, data)
	_, second := reviewSharedFixture(t, s, owner, []byte("unchecked"))
	stage := func(connection, id string) (string, error) {
		return s.StageSharedDocument(t.Context(), connection, id, selected)
	}
	if _, err := stage(conn, "chat"); !errors.Is(err, invalidPart) {
		t.Fatal("staged unconfirmed file")
	}
	for _, invalid := range [][]string{{selected, selected}, {selected, "missing"}} {
		if err := s.KeepSharedDocuments(invalid); err == nil {
			t.Fatal("accepted incomplete or duplicate list")
		}
	}
	if err := s.KeepSharedDocuments([]string{selected}); err != nil {
		t.Fatal(err)
	}
	s.dropSharedFilesLocked(owner)
	if _, err := second.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatal("unchecked file retained")
	}
	if _, err := stage("wrong", "chat"); !errors.Is(err, errDisconnected) || requests.Load() != 0 {
		t.Fatal("staged before send or on foreign connection")
	}
	if got, err := stage(conn, "chat"); got != "" || err == nil || err.Error() != "dsh/file-unknown" {
		t.Fatal("unexpected receipt", err)
	}
	if _, err := stage(conn, "another"); !errors.Is(err, invalidPart) {
		t.Fatal("accepted foreign chat")
	}
	if got, err := stage(conn, "chat"); got != "local-test" || err != nil || requests.Load() != 2 {
		t.Fatal("explicit retry failed", err)
	}
	s.ReleaseSharedDocument(selected)
	if _, err := first.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatal("removed file retained")
	}
	if _, err := stage(conn, "chat"); !errors.Is(err, invalidPart) {
		t.Fatal("reused removed file")
	}
}

func TestSharedDocumentRevokedAndReconnected(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	none := func(http.ResponseWriter, *http.Request) { t.Error("stale attachment reached host") }
	conn := promptHost(t, s, none)
	revoked := make(chan struct{})
	old := &mobile.OpenedFile{DocumentCount: 1, Revoked: revoked}
	expired, f := reviewSharedFixture(t, s, old, []byte("first"))
	close(revoked)
	if err := s.KeepSharedDocuments([]string{expired}); err == nil {
		t.Fatal("accepted expired preview")
	}
	next := &mobile.OpenedFile{DocumentCount: 1}
	keep, g := reviewSharedFixture(t, s, next, []byte("next"))
	if err := s.KeepSharedDocuments([]string{expired}); err == nil {
		t.Fatal("accepted old preview")
	}
	if err := s.KeepSharedDocuments([]string{keep}); err != nil {
		t.Fatal(err)
	}
	current := promptHost(t, s, none)
	if _, err := s.StageSharedDocument(t.Context(), conn, "chat", keep); !errors.Is(err, errDisconnected) {
		t.Fatal("accepted old connection")
	}
	if _, err := s.StageSharedDocument(t.Context(), current, "chat", keep); !errors.Is(err, invalidPart) {
		t.Fatal("old file crossed hosts")
	}
	for _, file := range []*os.File{f, g} {
		if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
			t.Fatal("file retained after replacement")
		}
	}
}

func TestSharedDocumentLegacySize(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	var requests atomic.Int32
	conn := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/api/session/uploadFileBinary" {
			t.Error("sent oversize fallback")
		}
		w.WriteHeader(http.StatusNotFound)
	})
	owner := &mobile.OpenedFile{DocumentCount: 1}
	selected, file := reviewSharedFixture(t, s, owner, []byte("large"))
	const size = (30 << 20) + 1
	if err := file.Truncate(size); err != nil {
		t.Fatal(err)
	}
	s.sharedFiles[selected].size = size
	if err := s.KeepSharedDocuments([]string{selected}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StageSharedDocument(t.Context(), conn, "chat", selected); err == nil || err.Error() != "dsh/file-too-large" || requests.Load() != 1 {
		t.Fatal("legacy cap not enforced", err)
	}
	if _, err := file.Stat(); err != nil {
		t.Fatal("failed send lost the source")
	}
}

func TestSharedDocumentPageOwnership(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	conn := promptHost(t, s, func(http.ResponseWriter, *http.Request) { t.Error("unreviewed file uploaded") })
	owner := &mobile.OpenedFile{DocumentCount: 2}
	key, accepted := reviewSharedFixture(t, s, owner, []byte("keep"))
	_, pending := reviewSharedFixture(t, s, owner, []byte("preview"))
	if err := s.KeepSharedDocuments([]string{key}); err != nil {
		t.Fatal(err)
	}
	s.dropSharedFilesLocked(owner)
	if _, err := pending.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatal("abandoned preview retained")
	}
	if _, err := accepted.Stat(); err != nil {
		t.Fatal("pause dropped accepted draft")
	}
	s.replay.OnUnload()
	if _, err := accepted.Stat(); !errors.Is(err, os.ErrClosed) || len(s.sharedFiles) != 0 || s.sharedAttachments != nil {
		t.Fatal("old page retained a file")
	}
	if _, err := s.StageSharedDocument(t.Context(), conn, "chat", key); !errors.Is(err, invalidPart) {
		t.Fatal("old handle staged in new page")
	}
}

func TestSharedDocumentUnloadDuringSend(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	started, finish := make(chan struct{}), make(chan struct{})
	conn := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		close(started)
		<-finish
		io.WriteString(w, `{"ok":true,"value":{"receiptId":"late"}}`)
	})
	owner := &mobile.OpenedFile{DocumentCount: 1}
	handle, _ := reviewSharedFixture(t, s, owner, []byte("selected"))
	if err := s.KeepSharedDocuments([]string{handle}); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		got, err := s.StageSharedDocument(t.Context(), conn, "chat", handle)
		if got != "" {
			t.Error("late receipt crossed page unload")
		}
		result <- err
	}()
	select {
	case <-started:
	case err := <-result:
		t.Fatal("did not reach host", err)
	}
	s.replay.OnUnload()
	close(finish)
	if err := <-result; !errors.Is(err, errDisconnected) {
		t.Fatal("accepted expired upload", err)
	}
}
