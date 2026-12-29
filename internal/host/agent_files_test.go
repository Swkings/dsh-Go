package host

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func fileSession(t *testing.T, ctx context.Context, client *Client) (*Channel, fields) {
	t.Helper()
	client.file = "local-fixture"
	ch, err := client.Agents(ctx, func(fields) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ch.Close)
	session, err := ch.Call(ctx, "attach", fields{"key": "codex/one"})
	if err != nil || session["fileScope"] == nil || session["instanceId"] == nil {
		t.Fatal("missing attachment", err)
	}
	args := pick(session, "key", "fileScope", "instanceId")
	args["clientMessageId"] = "request"
	return ch, args
}

func fileChunk(a fields, index int, name string, size, offset int, part []byte) fields {
	m := maps.Clone(a)
	m["index"], m["size"], m["offset"], m["name"] = index, size, offset, name
	m["data"] = base64.StdEncoding.EncodeToString(part)
	return m
}

func TestAgentFileHost(t *testing.T) {
	ctx, client, root := agentFixture(t)
	ch, a := fileSession(t, ctx, client)
	uploads := filepath.Join(root, ".dsh-go", "uploads")
	delivery := filepath.Join(root, "deliveries")
	data := bytes.Repeat([]byte{0x00, 0x02, 0xfe, 0xff}, 5<<18)
	chunks := func(i, offset int) fields {
		return fileChunk(a, i, "report.bin", len(data), offset, data[offset:min(len(data), offset+agentChunkSize)])
	}
	call := func(op string, args fields) fields {
		t.Helper()
		r, err := ch.Call(ctx, "agent-file-"+op, args)
		if err != nil {
			t.Fatal(op, err)
		}
		if len(r) != 1 || r["upload"] != nil || r["path"] != nil {
			t.Fatal("raw upload reference")
		}
		return r
	}
	assertFiles := func(n int) {
		t.Helper()
		entries, err := os.ReadDir(uploads)
		if err != nil || len(entries) != n {
			t.Fatal("unexpected uploads", len(entries), n, err)
		}
	}
	call("stage", chunks(0, 0))
	assertFiles(1)
	a["count"], a["placement"], a["text"] = 1, "followup", "   review "
	if _, err := ch.Call(ctx, "agent-file-submit", a); err != errFileInvalid {
		t.Fatal("premature submit", err)
	}
	if _, err := os.Stat(delivery); !os.IsNotExist(err) {
		t.Fatal("forwarded incomplete input")
	}
	other, b := fileSession(t, ctx, client)
	if _, err := other.Call(ctx, "agent-file-cancel", a); err != errFileStale {
		t.Fatal("other connection", err)
	}
	if _, err := ch.Call(ctx, "agent-file-stage", fileChunk(b, 0, "x", 1, 0, []byte("x"))); err != errFileStale {
		t.Fatal("other scope", err)
	}
	if _, err := other.request(ctx, "put-file", fields{"key": a["key"], "fileScope": a["fileScope"], "expectedInstanceId": a["instanceId"], "name": "x", "data": "YQ=="}); err == nil || err.Error() != "attachment-cancelled" {
		t.Fatal("host accepted borrowed scope", err)
	}
	call("cancel", a)
	assertFiles(0)
	for offset := 0; offset < len(data); offset += agentChunkSize {
		args := chunks(0, offset)
		args["path"], args["upload"] = "forged", "forged"
		for range 2 {
			if call("stage", args)["complete"] != (offset+agentChunkSize >= len(data)) {
				t.Fatal("invalid acknowledgement")
			}
		}
	}
	first := filepath.Join(uploads, "report.bin")
	if actual, err := os.ReadFile(first); err != nil || !bytes.Equal(actual, data) {
		t.Fatal("binary chunks changed", err)
	}
	call("stage", chunks(1, 0))
	call("cancel", a)
	assertFiles(1)
	call("stage", fileChunk(a, 1, "report.bin", 1, 0, []byte("x")))
	a["count"], a["paths"] = 2, []any{"forged"}
	if call("submit", a)["accepted"] != true {
		t.Fatal("delivery")
	}
	a["placement"] = "turn"
	if call("submit", a)["accepted"] != true {
		t.Fatal("repeat should only read delivery")
	}
	assertFiles(2)
	raw, err := os.ReadFile(delivery)
	var entry struct {
		Input     struct{ Text, ClientMessageId string }
		Placement string
	}
	if err != nil || json.Unmarshal(raw, &entry) != nil || entry.Input.ClientMessageId != "request" || entry.Placement != "followup" ||
		entry.Input.Text != "review\n\nAttached file: "+first+"\nAttached file: "+filepath.Join(uploads, "report-2.bin") {
		t.Fatal("incorrect or duplicate delivery", err)
	}
	a["clientMessageId"] = "next"
	call("stage", chunks(0, 0))
	assertFiles(3)
	if _, err := ch.Call(ctx, "attach", fields{"key": a["key"]}); err != nil {
		t.Fatal(err)
	}
	assertFiles(2)
	if _, err := ch.Call(ctx, "agent-file-stage", chunks(0, 0)); err != errFileStale {
		t.Fatal("replaced attachment", err)
	}
}

func TestAgentFileBoundaries(t *testing.T) {
	ch := &Channel{}
	caps := fields{"fileUploads": float64(1)}
	view := fields{"key": "k", "instanceId": "i", "fileScope": "s", "cwd": t.TempDir(), "capabilities": caps}
	ch.attachSession(view)
	if view["fileScope"] != nil {
		t.Fatal("paired session got a file scope")
	}
	ch.local = true
	delete(caps, "fileUploads")
	view["fileScope"] = "s"
	ch.attachSession(view)
	if view["fileScope"] != nil {
		t.Fatal("old host got a file scope")
	}
	caps["fileUploads"] = float64(1)
	view["fileScope"] = "s"
	ch.attachSession(view)
	args := fileChunk(fields{"clientMessageId": "r", "key": "k", "instanceId": "i", "fileScope": "s"}, 0, "file", 1, 0, []byte("x"))
	for _, bad := range []fields{{"clientMessageId": ""}, {"index": 1}, {"offset": 1}, {"offset": 0.5}, {"size": 0}, {"size": 200<<20 + 1}, {"size": 2}, {"name": ".."}, {"name": "../outside"}, {"name": "c:\\path"}, {"name": "data\ntext"}, {"name": "x:y"}, {"data": "????"}} {
		m := maps.Clone(args)
		maps.Copy(m, bad)
		if _, err := ch.Call(t.Context(), "agent-file-stage", m); err != errFileInvalid {
			t.Fatal("accepted invalid metadata", bad, err)
		}
	}
	if _, err := ch.Call(t.Context(), "put-file", args); err == nil {
		t.Fatal("unscoped upload")
	}
	raw, _ := ch.attachments.Load("k")
	state := raw.(*agentAttachment)
	state.id = "r"
	state.files = []agentUpload{{size: 200 << 20, path: "first"}, {size: 200 << 20, path: "second"}}
	args["index"] = 2
	if _, err := ch.Call(t.Context(), "agent-file-stage", args); err != errFileInvalid {
		t.Fatal("over 400 MiB", err)
	}
}

func TestAgentFileBadReplies(t *testing.T) {
	root := t.TempDir()
	var submissions, uploads, lookups atomic.Int32
	client := channelPeer(t, func(ctx context.Context, ws *websocket.Conn) {
		wsjson.Write(ctx, ws, fields{"op": "ready", "v": 1})
		for {
			var cmd fields
			if wsjson.Read(ctx, ws, &cmd) != nil {
				return
			}
			var result fields
			switch cmd["op"] {
			case "attach":
				result = fields{"key": "codex/one", "instanceId": "i", "fileScope": "s", "cwd": root, "capabilities": fields{"fileUploads": 1}}
			case "put-file":
				path := filepath.Join(root, ".dsh-go", "uploads", "x")
				if uploads.Add(1) == 1 {
					path = filepath.Join(root, "x")
				}
				result = fields{"path": path}
			case "submit":
				submissions.Add(1)
				result = fields{"accepted": "yes", "reason": "private"}
			case "submission":
				result = fields{"type": "input.delivery", "clientMessageId": "request", "state": "accepted", "placement": "turn", "result": fields{"accepted": true}}
				if lookups.Add(1) == 1 {
					result["clientMessageId"] = "other"
				}
			}
			wsjson.Write(ctx, ws, fields{"id": cmd["id"], "ok": true, "result": result})
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	ch, a := fileSession(t, ctx, client)
	m := fileChunk(a, 0, "x", 1, 0, []byte("x"))
	a["count"], a["placement"], a["text"] = 1, "turn", ""
	check := func(op string, args fields, want error) {
		t.Helper()
		if _, err := ch.Call(ctx, "agent-file-"+op, args); err != want {
			t.Fatalf("%s got %v want %v", op, err, want)
		}
	}
	check("stage", m, errFileStage)
	check("submit", a, errFileInvalid)
	check("cancel", a, nil)
	check("stage", m, nil)
	check("stage", fileChunk(a, 0, "x", 1, 0, []byte("y")), errFileInvalid)
	check("submit", a, errFileUnknown)
	a["text"] = "different"
	check("submit", a, errFileInvalid)
	a["text"] = ""
	check("stage", m, nil)
	check("submit", a, errFileUnknown)
	check("submit", a, nil)
	if submissions.Load() != 1 || lookups.Load() != 2 || uploads.Load() != 2 {
		t.Fatal("resubmitted after a lost or corrupt acknowledgement")
	}
}

func TestAgentFileConcurrentSwitch(t *testing.T) {
	root := t.TempDir()
	started, release := make(chan struct{}), make(chan struct{})
	client := channelPeer(t, func(ctx context.Context, ws *websocket.Conn) {
		wsjson.Write(ctx, ws, fields{"op": "ready", "v": 1})
		scope := "original"
		var pending any
		for {
			var cmd fields
			if wsjson.Read(ctx, ws, &cmd) != nil {
				return
			}
			switch cmd["op"] {
			case "attach":
				view := fields{"key": "codex/one", "instanceId": "i", "fileScope": scope, "cwd": root, "capabilities": fields{"fileUploads": 1}}
				wsjson.Write(ctx, ws, fields{"id": cmd["id"], "ok": true, "result": view})
				if pending != nil {
					select {
					case <-release:
					case <-ctx.Done():
						return
					}
					wsjson.Write(ctx, ws, fields{"id": pending, "ok": true, "result": fields{"path": filepath.Join(root, ".dsh-go", "uploads", "x")}})
				}
			case "put-file":
				pending, scope = cmd["id"], "replacement"
				close(started)
			default:
				t.Error("unexpected command", cmd["op"])
				return
			}
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	ch, old := fileSession(t, ctx, client)
	staged := make(chan error, 1)
	go func() {
		_, err := ch.Call(ctx, "agent-file-stage", fileChunk(old, 0, "x", 1, 0, []byte("x")))
		staged <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := ch.Call(ctx, "agent-file-stage", fileChunk(old, 0, "x", 1, 0, []byte("x"))); err == nil || err.Error() != "agent-file/busy" {
		t.Fatal("concurrent stage", err)
	}
	replacement, err := ch.Call(ctx, "attach", fields{"key": "codex/one"})
	close(release)
	if err != nil || replacement["fileScope"] != "replacement" {
		t.Fatal("reattach", err)
	}
	if err := <-staged; err != errFileStale {
		t.Fatal("accepted old scope acknowledgement", err)
	}
	for _, scope := range []string{"original", "replacement"} {
		old["fileScope"] = scope
		if _, err := ch.Call(ctx, "agent-file-submit", old); err != errFileStale {
			t.Fatal("adopted old receipt", err)
		}
	}
}
