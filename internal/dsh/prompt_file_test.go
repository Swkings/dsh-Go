package dsh

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestPromptFileHTTP(t *testing.T) {
	const name = "a # & + %.txt"
	const session = "s /#+?"
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/session/uploadFileBinary":
			q := r.URL.Query()
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/octet-stream" || len(q) != 2 || q.Get("sessionId") != session || q.Get("name") != name {
				t.Error("invalid raw upload metadata")
			}
			data, err := io.ReadAll(r.Body)
			if err != nil || r.ContentLength != 0 || len(data) != 0 {
				t.Error("zero-byte payload changed")
			}
			io.WriteString(w, `{"ok":true,"value":{"receiptId":"file-only"}}`)
		case "/api/session/prompt":
			id, args := readCall(t, r)
			want := object{"request": object{
				"requestId": "stable", "sessionId": session, "mode": "queue",
				"content": []any{object{"type": "file", "receiptId": "file-only"}},
			}}
			if !reflect.DeepEqual(args, want) {
				t.Error("file-only prompt lost its receipt")
			}
			json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true}})
		default:
			t.Error("unexpected request")
		}
	})
	ctx := t.Context()
	receipt, err := c.StagePromptFile(ctx, session, name, bytes.NewReader(nil))
	if err != nil || receipt != "file-only" {
		t.Fatal("missing empty file receipt", err)
	}
	if err := c.PromptWithAttachments(ctx, session, "", "stable", nil, []string{receipt}); err != nil {
		t.Fatal(err)
	}
}

func TestPromptFileLegacy(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var probes, uploads atomic.Int32
	data := []byte{0, 1, 2, 255}
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/remote.mux":
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.CloseNow()
			var open object
			if wsjson.Read(ctx, conn, &open) != nil || wsjson.Write(ctx, conn, object{
				"type": "item", "streamId": open["streamId"], "value": object{"type": "ready", "clientId": "generation"},
			}) != nil {
				t.Error("ready handshake failed")
				return
			}
			_, _, _ = conn.Read(ctx)
		case rawFilePath:
			b, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(b, data) || r.ContentLength != int64(len(data)) {
				t.Error("raw upload not rewound")
			}
			if probes.Add(1) == 1 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			io.WriteString(w, `{"ok":true,"value":{"receiptId":"raw"}}`)
		case "/api/fileUploads/upload":
			uploads.Add(1)
			id, args := readCall(t, r)
			expected := object{"agentId": "one", "request": object{"name": "x.bin", "data": base64.StdEncoding.EncodeToString(data)}}
			if !reflect.DeepEqual(args, expected) {
				t.Error("fallback not rewound")
			}
			json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": object{"ok": true, "value": object{"receiptId": "inline"}}})
		default:
			t.Error("unexpected fallback")
		}
	})
	m, err := c.link(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := os.CreateTemp(t.TempDir(), "private-*")
	if err != nil {
		t.Fatal(err)
	}
	defer tmp.Close()
	if _, err := tmp.Write(data); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if got, err := c.StagePromptFile(ctx, "one", "x.bin", tmp); err != nil || got != "inline" {
			t.Fatal("old host upload failed", err)
		}
	}
	if _, err := c.StagePromptFile(ctx, "one", "x.bin", io.NewSectionReader(bytes.NewReader(nil), 0, maxInlineFile+1)); !errors.Is(err, errFileTooLarge) {
		t.Fatal("oversized inline file accepted")
	}
	if probes.Load() != 1 || uploads.Load() != 2 {
		t.Fatal("missing-route evidence not reused for this generation")
	}
	m.socket.CloseNow()
	select {
	case <-m.done:
	case <-ctx.Done():
		t.Fatal("old socket not retired")
	}
	if _, err := c.link(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := c.StagePromptFile(ctx, "one", "x.bin", tmp); err != nil || got != "raw" || uploads.Load() != 2 {
		t.Fatal("old 404 survived reconnect", err)
	}
}

func TestPromptFileNoReplay(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		reply  string
		want   error
	}{
		{"disconnect", 0, "", errFileUnknown},
		{"redirect", 307, "", errFileUnknown},
		{"denied", 403, "private", errFileRejected},
		{"too large", 413, "", errFileTooLarge},
		{"server error", 503, "private", errFileUnknown},
		{"rejected", 200, `{"ok":false,"error":{"code":"gateway/internal","message":"private"}}`, errFileRejected},
		{"empty receipt", 200, `{"ok":true,"value":{"receiptId":"   "}}`, errFileUnknown},
		{"malformed", 200, `{"ok":true,"value":{"receiptId":"unsafe"}} trailing`, errFileUnknown},
		{"oversized", 200, `{"ok":true,"value":{"receiptId":"unsafe"}}` + strings.Repeat(" ", 64<<10), errFileUnknown},
		{"unavailable", 404, "", errFileUnsupported},
		{"inline lost reply", 404, `{"ok":true,"value":{}}`, errFileUnknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var raw, inline atomic.Int32
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case rawFilePath:
					raw.Add(1)
					io.Copy(io.Discard, r.Body)
					if tt.status == 0 {
						panic(http.ErrAbortHandler)
					}
					if tt.status == 307 {
						w.Header().Set("Location", "/unexpected")
					}
					w.WriteHeader(tt.status)
					io.WriteString(w, tt.reply)
				case "/api/fileUploads/upload":
					inline.Add(1)
					if tt.reply == "" {
						w.WriteHeader(404)
						return
					}
					id, _ := readCall(t, r)
					json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": json.RawMessage(tt.reply)})
				default:
					t.Error("redirect or workspace upload attempted")
				}
			})
			got, err := c.StagePromptFile(t.Context(), "private", "private.txt", bytes.NewReader([]byte("private")))
			if got != "" || err != tt.want {
				t.Fatal("unstable error or receipt returned")
			}
			if raw.Load() != 1 || (tt.status == 404 && inline.Load() != 1) || (tt.status != 404 && inline.Load() != 0) {
				t.Fatal("unexpected upload retry")
			}
		})
	}
}

func TestPromptFileCancel(t *testing.T) {
	for _, closeClient := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		var count atomic.Int32
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			count.Add(1)
			io.Copy(io.Discard, r.Body)
			if !closeClient {
				cancel()
			}
			<-r.Context().Done()
		})
		if closeClient {
			c.Close()
		}
		if got, err := c.StagePromptFile(ctx, "one", "private.txt", bytes.NewReader([]byte("private"))); got != "" || !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled upload reported a different outcome")
		}
		if count.Load() > 1 || closeClient && count.Load() != 0 {
			t.Fatal("cancelled upload retried")
		}
	}
}

func TestPromptFileInvalid(t *testing.T) {
	ctx := t.Context()
	c := fixture(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid input reached the Host") })
	c.routes = map[string]subagent{"child": {parent: "one", mode: "continuable"}}
	for _, name := range []string{"", "/private/file.txt", `C:\private\file.txt`, "nul\x00name"} {
		if _, err := c.StagePromptFile(ctx, "one", name, bytes.NewReader(nil)); !errors.Is(err, errFileInvalid) {
			t.Fatal("unsafe file name accepted")
		}
	}
	if _, err := c.StagePromptFile(ctx, "one", "x.bin", io.NewSectionReader(bytes.NewReader(nil), 0, maxPromptFile+1)); !errors.Is(err, errFileTooLarge) {
		t.Fatal("oversized file accepted")
	}
	if _, err := c.StagePromptFile(ctx, "child", "x.bin", bytes.NewReader(nil)); !errors.Is(err, errFileUnsupported) {
		t.Fatal("child accepted staged file")
	}
	if err := c.PromptWithAttachments(ctx, "child", "ok", uuid(), nil, []string{"file"}); !errors.Is(err, errFileUnsupported) {
		t.Fatal("child accepted file receipt")
	}
	if err := c.PromptWithAttachments(ctx, "one", "", uuid(), nil, nil); err == nil || err.Error() != "dsh/empty-prompt" {
		t.Fatal("empty content accepted")
	}
	if err := c.PromptWithAttachments(ctx, "one", "ok", uuid(), nil, []string{" "}); !errors.Is(err, errFileInvalid) {
		t.Fatal("empty receipt accepted")
	}
}
