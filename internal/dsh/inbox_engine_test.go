package dsh

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Fork exactly at the durable insert, before a turn can claim it. That leaves
// a real, stopped inbox without needing a model or contacting a provider.
func TestInboxEngine(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c, err := Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Prompt(ctx, id, "pending", uuid()); err != nil {
		t.Fatal(err)
	}
	var at any
	stop := errors.New("read insert")
	err = c.stream(ctx, "session/follow", object{"request": object{"address": c.address(id), "maxMessages": 100}}, nil, "", func(d delivery) error {
		for _, raw := range list(obj(d.item)["records"]) {
			e := obj(obj(raw)["event"])
			if e["type"] == "agent/inbox/spliced" && len(list(obj(e["data"])["inserted"])) > 0 {
				at = e["seq"]
				break
			}
		}
		return stop
	})
	if !errors.Is(err, stop) || at == nil {
		t.Fatal("missing durable insert", err)
	}
	value, err := c.Call(ctx, "session/fork", object{"request": object{"sessionId": id, "atSeq": at}})
	if err != nil {
		t.Fatal(err)
	}
	fork := str(obj(value)["sessionId"])
	inbox, err := c.SessionInbox(ctx, fork)
	if err != nil || !inbox.Supported || len(inbox.Items) != 1 {
		t.Fatal("missing inherited prompt", err)
	}
	item := inbox.Items[0]
	if item.Slot != "next-turn" || !item.Human || item.Text != "pending" {
		t.Fatal("invalid inherited prompt")
	}
	_, err = c.UpdateInbox(ctx, fork, item.ID, item.Revision, "steer", "")
	if err == nil || err.Error() != "session/steer-unavailable" {
		t.Fatal("steered idle turn", err)
	}
	edited, err := c.UpdateInbox(ctx, fork, item.ID, item.Revision, "edit", "changed")
	if err != nil || edited.ReadFailed || len(edited.Items) != 1 || edited.Items[0].Text != "changed" {
		t.Fatal("edit not applied", err)
	}
	// Read back and withdraw through the original HostTunnel relay.
	s := wiretest.Start(t, base, token, true)
	conn, err := wire.Dial(ctx, s.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	session, err := remote.Open(ctx, s.Config, conn)
	if err != nil {
		t.Fatal(err)
	}
	peer, err := WithTunnel(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	_, err = peer.UpdateInbox(ctx, fork, item.ID, item.Revision, "remove", "")
	if err == nil || err.Error() != "session/inbox-changed" {
		t.Fatal("stale write", err)
	}
	read, err := peer.SessionInbox(ctx, fork)
	if err != nil || len(read.Items) != 1 || read.Items[0] != edited.Items[0] {
		t.Fatal("remote readback mismatch", err)
	}
	after, err := peer.UpdateInbox(ctx, fork, item.ID, read.Items[0].Revision, "remove", "")
	if err != nil || !after.Supported || after.ReadFailed || len(after.Items) != 0 {
		t.Fatal("remote removal failed", err)
	}
	local, err := c.SessionInbox(ctx, fork)
	if err != nil || !local.Supported || len(local.Items) != 0 {
		t.Fatal("withdrawal missing", err)
	}
}
