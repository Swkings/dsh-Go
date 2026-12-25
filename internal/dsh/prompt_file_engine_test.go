package dsh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Neither transport needs a model. The admission receipt, durable user event
// and page replay all precede any provider call.
func TestEnginePromptFile(t *testing.T) {
	base, token := testengine.Start(t)
	t.Run("http", func(t *testing.T) {
		c, err := Login(t.Context(), base, token)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		verifyPromptFile(t, c)
	})
	t.Run("tunnel", func(t *testing.T) {
		s := wiretest.Start(t, base, token, true)
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		conn, err := wire.Dial(ctx, s.Config)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		session, err := remote.Open(ctx, s.Config, conn)
		if err != nil {
			t.Fatal(err)
		}
		c, err := WithTunnel(ctx, session)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		verifyPromptFile(t, c)
	})
}

func verifyPromptFile(t *testing.T, c *Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	events := make(chan Event, 32)
	done := make(chan error, 1)
	go func() {
		done <- c.Watch(ctx, id, func(e Event) {
			select {
			case events <- e:
			case <-ctx.Done():
			}
		})
	}()
	wait := func(kind string) Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == kind && e.SessionID == id {
					return e
				}
			case <-done:
				t.Fatal("watch ended before", kind)
			case <-ctx.Done():
				t.Fatal("no watch event", kind)
			}
		}
	}
	wait("snapshot")
	const name = "笔记 #1 & 2.txt"
	data := []byte("private fixture contents\n")
	receipt, err := c.StagePromptFile(ctx, id, name, bytes.NewReader(data))
	if err != nil || receipt == "" {
		t.Fatal("failed to stage file", err)
	}
	// A receipt belongs to one live Session, even on the same host.
	other, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	err = c.PromptWithAttachments(ctx, other, "", uuid(), nil, []string{receipt})
	if e, ok := errors.AsType[*RemoteError](err); !ok || e.Code != "session/attachment-invalid" {
		t.Fatal("foreign receipt not rejected by Host")
	}
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAQAAAAECAYAAACp8Z5+AAAAEklEQVR4nGPwTt/yHxkzkC4AAAPnJlH/osXzAAAAAElFTkSuQmCC"
	image := Image{Name: "dot.png", MediaType: "image/png", Data: png}
	requestID := uuid()
	send := func() {
		t.Helper()
		if err := c.PromptWithAttachments(ctx, id, "notes", requestID, []Image{image}, []string{receipt}); err != nil {
			t.Fatal("host did not admit the staged attachment")
		}
	}
	send()
	msg := wait("append").Message
	if msg == nil || msg.Role != "user" || msg.Text != "notes" || msg.RequestID != requestID || len(msg.Attachments) != 2 {
		t.Fatal("watch did not preserve prompt and request ID")
	}
	first, file := msg.Attachments[0], msg.Attachments[1]
	if first.Kind != "image" || first.Name != image.Name || file.Kind != "file" || file.Name != name || file.Bytes != int64(len(data)) || file.AttachmentID == "" || file.AttachmentID == receipt {
		t.Fatal("attachment order, name, size or durable reference changed")
	}
	// A retry of the same prompt must confirm the delivery even after
	// successful admission has retired the temporary receipt.
	send()
	err = c.PromptWithAttachments(ctx, id, "different message", uuid(), nil, []string{receipt})
	if e, ok := errors.AsType[*RemoteError](err); !ok || e.Code != "session/attachment-invalid" {
		t.Fatal("retired receipt was not rejected for a different request ID")
	}
	replay, err := c.MessageAt(ctx, id, msg.Seq)
	if err != nil || replay.Text != msg.Text || replay.RequestID != requestID || !slices.Equal(replay.Attachments, msg.Attachments) {
		t.Fatal("session/page diverged from Watch")
	}
	raw, _ := json.Marshal(replay)
	if bytes.Contains(raw, []byte(receipt)) || bytes.Contains(raw, []byte("private fixture contents")) || bytes.Contains(raw, []byte(png)) {
		t.Fatal("receipt or inline data appeared in history")
	}
	if err := c.Cancel(ctx, id); err != nil {
		t.Fatal("session cancellation failed")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal("watch did not stop")
	}
}
