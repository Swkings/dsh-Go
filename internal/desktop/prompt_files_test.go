package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func promptHost(t *testing.T, s *Service, handle http.HandlerFunc) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-files", Value: "fixture"})
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		handle(w, r)
	}))
	t.Cleanup(server.Close)
	if _, err := s.Connect(t.Context(), server.URL+"/?token=fixture"); err != nil {
		t.Fatal(err)
	}
	connection, err := s.PromptConnection()
	if err != nil || connection == "" {
		t.Fatal("missing prompt connection", err)
	}
	return connection
}

func promptPart(offset int, data string) PromptChunk {
	return PromptChunk{Upload: "upload-one", Name: "讲义 #1.txt", Size: 6, Offset: offset,
		Data: base64.StdEncoding.EncodeToString([]byte(data))}
}

func TestPromptFileParts(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	connection := promptHost(t, s, func(http.ResponseWriter, *http.Request) {
		t.Error("incomplete or invalid file reached the host")
	})
	ctx := t.Context()
	first := promptPart(0, "ab")
	canceled, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.StagePromptFile(canceled, connection, "chat", first); !errors.Is(err, context.Canceled) || len(s.promptFiles) != 0 {
		t.Fatal("canceled first chunk retained its buffer")
	}
	for _, tc := range []struct {
		name string
		edit func(*PromptChunk)
	}{
		{"upload", func(p *PromptChunk) { p.Upload = "" }},
		{"name", func(p *PromptChunk) { p.Name = "  " }},
		{"path", func(p *PromptChunk) { p.Name = "../file" }},
		{"windows", func(p *PromptChunk) { p.Name = `dir\file` }},
		{"nul", func(p *PromptChunk) { p.Name = "x\x00y" }},
		{"size", func(p *PromptChunk) { p.Size = 0 }},
		{"limit", func(p *PromptChunk) { p.Size = 200<<20 + 1 }},
		{"offset", func(p *PromptChunk) { p.Offset = -1 }},
		{"past-end", func(p *PromptChunk) { p.Offset = p.Size }},
		{"no-start", func(p *PromptChunk) { p.Offset = 2 }},
		{"overflow", func(p *PromptChunk) { p.Size = 1 }},
		{"empty", func(p *PromptChunk) { p.Data = "" }},
		{"encoding", func(p *PromptChunk) { p.Data = "!" }},
		{"ignored-whitespace", func(p *PromptChunk) { p.Data = strings.Repeat("\n", 1024) + "YQ==" }},
		{"chunk-limit", func(p *PromptChunk) {
			*p = promptPart(0, strings.Repeat("x", 1<<20+1))
			p.Size = 2 << 20
		}},
	} {
		part := first
		tc.edit(&part)
		if _, err := s.StagePromptFile(ctx, connection, "chat", part); !errors.Is(err, invalidPart) || len(s.promptFiles) != 0 {
			t.Fatalf("%s: invalid first chunk retained", tc.name)
		}
	}
	if _, err := s.StagePromptFile(ctx, connection, "", first); !errors.Is(err, invalidPart) || len(s.promptFiles) != 0 {
		t.Fatal("accepted file without a session")
	}
	if _, err := s.StagePromptFile(ctx, connection, "chat", first); err != nil || len(s.promptFiles) != 1 {
		t.Fatal("first part was not held locally", err)
	}
	s.DiscardPromptFile(first.Upload)
	if len(s.promptFiles) != 0 {
		t.Fatal("discard retained a partial upload")
	}
	if _, err := s.StagePromptFile(ctx, connection, "chat", promptPart(2, "cdef")); !errors.Is(err, invalidPart) {
		t.Fatal("discarded upload resumed")
	}
	for _, change := range []string{"duplicate", "overlap", "gap", "name", "size", "session"} {
		if receipt, err := s.StagePromptFile(ctx, connection, "chat", first); err != nil || receipt != "" {
			t.Fatal("failed to stage first chunk", err)
		}
		id, part := "chat", promptPart(2, "cd")
		switch change {
		case "duplicate":
			part = first
		case "overlap":
			part.Offset--
		case "gap":
			part.Offset++
		case "name":
			part.Name = "different"
		case "size":
			part.Size++
		case "session":
			id = "other"
		}
		if _, err := s.StagePromptFile(ctx, connection, id, part); !errors.Is(err, invalidPart) {
			t.Fatalf("accepted %s", change)
		}
		s.DiscardPromptFile(first.Upload)
	}
}

func TestPromptFileMixedMessage(t *testing.T) {
	type object = map[string]any
	const requestID = "39a47119-7fb9-4c0d-a989-a0e3f84f23e4"
	const receipt = "host-file-receipt"
	image := dsh.Image{Name: "image.png", Data: "AQID", MediaType: "image/png"}
	first := strings.Repeat("a", 1<<20)
	content := first + "π" + "\x00\xff"
	var uploads, prompts atomic.Int32
	s := New(nil)
	defer s.ServiceShutdown()
	connection := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session/uploadFileBinary":
			uploads.Add(1)
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != content || r.URL.Query().Get("sessionId") != "chat" ||
				r.URL.Query().Get("name") != "讲义 #1.txt" || r.ContentLength != int64(len(content)) {
				t.Error("chunk order, binary data or session changed")
			}
			json.NewEncoder(w).Encode(object{"ok": true, "value": object{"receiptId": receipt}})
		case "/api/session/prompt":
			prompts.Add(1)
			var rpc struct {
				RPCID   string `json:"rpcId"`
				Payload struct{ Args struct{ Request object } }
			}
			want := object{"sessionId": "chat", "mode": "queue", "requestId": requestID, "content": []any{
				object{"type": "text", "text": "notes"},
				object{"type": "image", "data": image.Data, "mediaType": image.MediaType, "name": image.Name},
				object{"type": "file", "receiptId": receipt},
			}}
			if json.NewDecoder(r.Body).Decode(&rpc) != nil || rpc.RPCID == "" || rpc.RPCID == requestID ||
				!reflect.DeepEqual(rpc.Payload.Args.Request, want) {
				t.Error("mixed prompt lost its independent requestId, receipt or image")
			}
			json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": rpc.RPCID, "result": object{"ok": true}})
		default:
			t.Error("unexpected attachment endpoint")
		}
	})
	ctx := t.Context()
	var result string
	offset := 0
	for _, piece := range []string{first, "π", "\x00\xff"} {
		part := promptPart(offset, piece)
		part.Size = len(content)
		var err error
		result, err = s.StagePromptFile(ctx, connection, "chat", part)
		offset += len(piece)
		if err != nil || offset < len(content) && (result != "" || uploads.Load() != 0) {
			t.Fatal("only the final chunk may stage data on the host", err)
		}
	}
	if result != receipt || len(s.promptFiles) != 0 || uploads.Load() != 1 {
		t.Fatal("completed upload retained data or missed its receipt")
	}
	if err := s.SendWithFiles(ctx, connection, "chat", "notes", "", nil, []string{result}); err == nil {
		t.Fatal("accepted missing request ID")
	}
	if err := s.SendWithFiles(ctx, connection, "chat", "notes", requestID, []dsh.Image{image}, []string{result}); err != nil || prompts.Load() != 1 {
		t.Fatal("mixed prompt was not sent exactly once", err)
	}
}

func TestPromptFileLimits(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	connection := promptHost(t, s, func(http.ResponseWriter, *http.Request) {
		t.Error("pending data reached the host")
	})
	part := promptPart(0, "ab")
	part.Size = 200 << 20
	if receipt, err := s.StagePromptFile(t.Context(), connection, "chat", part); err != nil || receipt != "" {
		t.Fatal("small initial part refused", err)
	}
	f := s.promptFiles[part.Upload]
	if f == nil || f.received != 2 || len(f.chunks) != 1 || cap(f.chunks[0].data) > 1<<20 {
		t.Fatal("allocated the declared file size before receiving it")
	}
	// Exercise accounting at the transfer limit without allocating 400 MiB.
	f.received = 200<<20 - 1
	s.promptFiles["two"] = &pendingFile{received: 200<<20 - 1}
	part.Upload = "three"
	part.Data = "YWJj"
	if _, err := s.StagePromptFile(t.Context(), connection, "chat", part); err == nil || err.Error() != "dsh/file-too-large" {
		t.Fatal("over-budget upload accepted")
	}
	s.Disconnect()
	if len(s.promptFiles) != 0 {
		t.Fatal("disconnect retained pending data")
	}
}

func TestPromptFileRewind(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	connection := promptHost(t, s, func(http.ResponseWriter, *http.Request) {
		t.Error("reading chunks should not call the host")
	})
	var reader io.ReadSeeker
	for _, part := range []PromptChunk{promptPart(0, "ab"), promptPart(2, "c"), promptPart(3, "def")} {
		_, current, err := s.appendFile(connection, "chat", part)
		if err != nil {
			t.Fatal(err)
		}
		reader = current
	}
	for _, tc := range []struct {
		offset int64
		want   string
	}{{1, "bcde"}, {3, "def"}, {6, ""}, {0, "abcd"}} {
		if _, err := reader.Seek(tc.offset, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(io.LimitReader(reader, 4))
		if err != nil || string(data) != tc.want {
			t.Fatal("seek across file chunk boundaries failed", err)
		}
	}
}

func TestPromptFileReceiptBoundary(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	ctx := t.Context()
	var count atomic.Int32
	connection := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			io.WriteString(w, `{"ok":true,"value":{"receiptId":" "}}`)
		} else {
			io.WriteString(w, `{"ok":true,"value":{"receiptId":"one"}}`)
		}
	})
	full := promptPart(0, "abcdef")
	if result, err := s.StagePromptFile(ctx, connection, "chat", full); result != "" || err == nil || err.Error() != "dsh/file-unknown" {
		t.Fatal("accepted a malformed host receipt")
	}
	if err := s.SendWithFiles(ctx, connection, "chat", "notes", "request", nil, []string{" "}); err == nil || count.Load() != 1 {
		t.Fatal("invalid receipt reached prompt admission")
	}
	result, err := s.StagePromptFile(ctx, connection, "chat", full)
	if err != nil || result != "one" || count.Load() != 2 {
		t.Fatal("could not stage after an explicitly requested retry", err)
	}
	if _, err := s.StagePromptFile(ctx, connection, "chat", promptPart(0, "ab")); err != nil {
		t.Fatal(err)
	}
	current := promptHost(t, s, func(http.ResponseWriter, *http.Request) {
		t.Error("forwarded a previous host's receipt or upload")
	})
	if connection == current || len(s.promptFiles) != 0 {
		t.Fatal("host switch retained the old generation or partial upload")
	}
	if _, err := s.StagePromptFile(ctx, connection, "chat", full); !errors.Is(err, errDisconnected) {
		t.Fatal("old connection staged a new file")
	}
	if _, err := s.StagePromptFile(ctx, current, "chat", promptPart(2, "cdef")); !errors.Is(err, invalidPart) {
		t.Fatal("new connection completed a previous upload")
	}
	if err := s.SendWithFiles(ctx, connection, "chat", "notes", "request", nil, []string{result}); !errors.Is(err, errDisconnected) {
		t.Fatal("old receipt crossed a connection change")
	}
}

func TestPromptFileInterrupted(t *testing.T) {
	for _, mode := range []string{"cancel", "replace"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			upload, abort := context.WithCancel(ctx)
			defer abort()
			s := New(nil)
			defer s.ServiceShutdown()
			started, closed := make(chan struct{}), make(chan struct{})
			connection := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				close(started)
				select {
				case <-r.Context().Done():
					close(closed)
				case <-ctx.Done():
				}
			})
			done := make(chan error, 1)
			go func() {
				receipt, err := s.StagePromptFile(upload, connection, "chat", promptPart(0, "abcdef"))
				if receipt != "" {
					t.Error("canceled upload returned a receipt")
				}
				done <- err
			}()
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("staging never started")
			}
			want := context.Canceled
			if mode == "cancel" {
				abort()
			} else {
				want = errDisconnected
				promptHost(t, s, func(http.ResponseWriter, *http.Request) {
					t.Error("retried a canceled upload on the replacement host")
				})
			}
			if err := <-done; !errors.Is(err, want) || len(s.promptFiles) != 0 {
				t.Fatal("pending upload outlived its caller or host", err)
			}
			select {
			case <-closed:
			case <-ctx.Done():
				t.Fatal("host body transfer remained active")
			}
		})
	}
}
