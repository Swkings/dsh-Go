package dsh

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestAttachmentTranscript(t *testing.T) {
	part := object{"type": "image", "offloaded": true, "attachment": object{
		"attachmentId": "img", "mediaType": "image/png", "name": "sample.png", "width": 3.0, "height": 4.0,
		"data": "untrusted inline content", "url": "https://example.invalid/private",
	}}
	file := object{"type": "file", "attachment": object{"attachmentId": "file", "name": "file.txt", "bytes": 2.0}}
	content := []any{object{"type": "text", "text": "first "}, part, object{"type": "text", "text": "second"}, file}
	event := object{"type": "user/message", "data": object{"content": content, "source": object{"kind": "user"}}}
	msg := durableMessage(event, 42)
	if msg == nil || msg.Text != "first second" || len(msg.Attachments) != 2 || !msg.Attachments[0].Offloaded || msg.Attachments[1].Kind != "file" || msg.Attachments[1].Name != "file.txt" {
		t.Fatal("attachment order or text changed")
	}
	for _, kind := range []string{"tool/result", "assistant/message"} {
		only := durableMessage(object{"type": kind, "data": object{"message": object{"content": []any{part}}}}, 43)
		if only == nil || only.Text != "" || len(only.Attachments) != 1 || only.Attachments[0] != msg.Attachments[0] {
			t.Fatal("lost image-only message", kind)
		}
	}
	view, _ := json.Marshal(msg)
	if strings.Contains(string(view), "untrusted") || strings.Contains(string(view), "private") {
		t.Fatal("forwarded untrusted resource")
	}
}

func TestAttachmentProtocol(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ref := Attachment{Kind: "image", AttachmentID: "photo", Name: "sample.png", MediaType: "image/png", Width: 4, Height: 4, Bytes: 75, Offloaded: true}
	const data = "iVBORw0KGgoAAAANSUhEUgAAAAQAAAAECAYAAACp8Z5+AAAAEklEQVR4nGPwTt/yHxkzkC4AAAPnJlH/osXzAAAAAElFTkSuQmCC"
	expected := object{"attachmentId": "photo", "mediaType": "image/png", "name": "sample.png", "width": 4.0, "height": 4.0, "bytes": 75.0}
	type response struct {
		full bool
		code string
	}
	answers := []response{
		{true, "permission/denied"},
		{true, "session/attachment-invalid"},
		{true, "gateway/arguments-invalid"}, {false, ""}, // no mux, no cache
		{true, "gateway/input-invalid"}, {false, "gateway/internal"}, // failed fallback
		{true, "gateway/input-invalid"}, {false, ""}, {false, ""}, // cache legacy
		{true, ""}, {true, "gateway/arguments-invalid"}, // confirmed new Host never downgrades
	}
	var calls atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/remote.mux" {
			conn, err := websocket.Accept(w, r, nil)
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.CloseNow()
			var open object
			if err = wsjson.Read(ctx, conn, &open); err != nil {
				t.Error(err)
				return
			}
			err = wsjson.Write(ctx, conn, object{"type": "item", "streamId": open["streamId"], "value": object{"type": "ready", "clientId": "generation"}})
			if err != nil {
				t.Error(err)
				return
			}
			_, _, _ = conn.Read(ctx)
			return
		}
		id, args := readCall(t, r)
		n := int(calls.Add(1)) - 1
		if n >= len(answers) || r.URL.Path != "/api/session/attachment" {
			t.Error("unexpected attachment RPC")
			return
		}
		answer := answers[n]
		want := object{"sessionId": "s"}
		if answer.full {
			want["attachment"] = expected
		} else {
			want["attachmentId"] = "photo"
		}
		if !reflect.DeepEqual(args, object{"request": want}) {
			t.Errorf("wrong request %d", n)
		}
		result := object{"ok": true, "value": object{"attachment": expected, "data": data}}
		if answer.code != "" {
			result = object{"ok": false, "error": object{"code": answer.code}}
		}
		json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": result})
	})
	read := func(code string) {
		t.Helper()
		img, err := c.Attachment(ctx, "s", ref)
		if code == "" {
			if err != nil || img.Data != data || img.Name != ref.Name || img.MediaType != ref.MediaType {
				t.Fatal("invalid image readback", err)
			}
		} else if problem, ok := errors.AsType[*RemoteError](err); !ok || problem.Code != code {
			t.Fatal("lost rejection", code, err)
		}
	}
	read("permission/denied")
	read("session/attachment-invalid")
	read("")
	m, err := c.link(ctx)
	if err != nil {
		t.Fatal(err)
	}
	read("gateway/internal")
	read("")
	read("")
	m.socket.CloseNow()
	select {
	case <-m.done:
	case <-ctx.Done():
		t.Fatal("mux did not retire")
	}
	if _, err = c.link(ctx); err != nil {
		t.Fatal(err)
	}
	read("")
	read("gateway/arguments-invalid")
	if int(calls.Load()) != len(answers) {
		t.Fatal("unexpected number of calls")
	}
}

func TestAttachmentInvalidReplies(t *testing.T) {
	ref := Attachment{Kind: "image", AttachmentID: "photo", MediaType: "image/png"}
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\n"))
	for _, bad := range []object{
		{"attachment": object{"attachmentId": "other", "mediaType": "image/png"}, "data": png},
		{"attachment": object{"attachmentId": "photo", "mediaType": "image/jpeg"}, "data": png},
		{"attachment": object{"attachmentId": "photo", "mediaType": "image/png", "bytes": 100.0}, "data": png},
		{"attachment": ref.reference(), "data": "https://example.invalid/pixel"},
		{"attachment": ref.reference(), "data": base64.StdEncoding.EncodeToString([]byte("<svg/>"))},
	} {
		if image, err := ref.image(bad); !errors.Is(err, errProtocol) || image.Data != "" {
			t.Fatal("accepted unrelated or non-raster response")
		}
	}
}
