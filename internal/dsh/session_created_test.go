package dsh

import (
	"context"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestSessionCreatedEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal("isolated Host login failed")
	}
	defer c.Close()
	start := time.Now().UnixMilli()
	id, err := c.Create(ctx, "", "")
	if err != nil || c.Rename(ctx, id, "Original") != nil {
		t.Fatal("could not create test session")
	}
	at := c.SessionCreatedAt(ctx, id)
	if at < start || at > time.Now().UnixMilli() {
		t.Fatal("missing first log time")
	}
	fork, err := c.Fork(ctx, id, new(int64))
	if err != nil || c.Rename(ctx, fork.SessionID, "Later") != nil {
		t.Fatal("could not create test fork")
	}
	if c.SessionCreatedAt(ctx, fork.SessionID) != at {
		t.Fatal("fork lost the copied log time")
	}
}
