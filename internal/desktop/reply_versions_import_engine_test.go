package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/gateway"
)

// Real remembered pairing and unmodified Host. No provider is configured.
// Create the fork outside this Service, as the Flutter client would.
func TestLegacyReplyVersionsEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	s, link := pairFixture(t, ctx)
	store := new(replyStore)
	s.computers, s.drafts.store = new(memoryStore), store
	events := make(chan dsh.Event, 128)
	indexed := make(chan string, 1)
	s.emit = func(name string, data any) {
		switch name {
		case "reply-versions":
			indexed <- data.(map[string]string)["connection"]
		case "chat":
			select {
			case events <- data.(dsh.Event):
			case <-ctx.Done():
			}
		}
	}
	u, _ := url.Parse(link)
	fp := gateway.ComputerFingerprint(u.Query().Get("k"))
	if _, err := s.ConnectLegacyPair(ctx, link, "Desktop", "", true, fp); err != nil {
		t.Fatal("isolated pairing failed")
	}
	c, conn, err := s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	send := func(id, request string) int64 {
		t.Helper()
		if err := s.Watch(id, -1, watchConnection(t, s)); err != nil {
			t.Fatal(err)
		}
		seq := int64(-1)
		for {
			select {
			case <-ctx.Done():
				t.Fatal("timed out waiting for local receipt")
			case event := <-events:
				if event.SessionID != id {
					continue
				}
				if event.Type == "snapshot" {
					if err := s.Send(ctx, id, "isolated prompt", request, nil); err != nil {
						t.Fatal("isolated prompt refused")
					}
				}
				if m := event.Message; event.Type == "append" && m != nil {
					if m.Role == "user" && m.RequestID == request {
						seq = m.Seq
					}
					if m.Role == "system" && seq >= 0 {
						return seq
					}
				}
			}
		}
	}
	parent, err := s.Create(ctx, "", "")
	if err != nil {
		t.Fatal("create failed")
	}
	start := send(parent, "044db59b-1484-40c6-b25b-05d43c9e1681")
	second := send(parent, "044db59b-1484-40c6-b25b-05d43c9e1682")
	child, err := c.ForkBeforePrompt(ctx, parent, second)
	if err != nil {
		t.Fatal("host fork failed")
	}

	scope := s.draftTarget().key
	before, err := s.ReplyVersions(conn)
	if err != nil || len(before.Forks) != 0 {
		t.Fatal("test fixture already indexed")
	}
	fork := ReplyFork{ParentSessionID: parent, ParentPromptSeq: second, ChildSessionID: child.SessionID, Edited: true}
	key := "flutter.reply.versions.computer." + fp[:16]
	pending, _ := json.Marshal(map[string]ReplyIndex{key: {Forks: []ReplyFork{fork}}})
	s.readPrefs = func(context.Context) ([]byte, error) { return pending, nil }
	initial, err := s.PreviewLegacyReplyVersions(ctx, scope)
	if err != nil || initial.Forks != 1 {
		t.Fatal("pending version missing", err)
	}
	own := send(child.SessionID, "044db59b-1484-40c6-b25b-05d43c9e1683")
	if err := s.ApplyLegacyReplyVersions(ctx, scope, initial.PreviewID); !errors.Is(err, errDrawerExpired) || store.writes != 0 {
		t.Fatal("applied a changed pending fork", err)
	}
	fork.ChildPromptSeq = &own
	wrongParent, inherited, foreign := fork, fork, fork
	wrongParent.ParentPromptSeq = start
	inherited.ChildPromptSeq = &start
	foreign.ChildSessionID = "absent"
	row, _ := json.Marshal(ReplyIndex{Forks: []ReplyFork{wrongParent, inherited, foreign, fork, fork}, Recent: []string{"absent", parent, child.SessionID}})
	prefs, _ := json.Marshal(map[string]string{
		key:                                    string(row),
		"flutter.reply.versions.computer.this": `{"forks":[]}`,
	})
	s.readPrefs = func(context.Context) ([]byte, error) { return prefs, nil }
	preview, err := s.PreviewLegacyReplyVersions(ctx, scope)
	if err != nil || preview.Forks != 1 || preview.Skipped != 4 || store.writes != 0 {
		t.Fatal("incorrect fork preview or unexpected write", err)
	}
	if err := s.ApplyLegacyReplyVersions(ctx, scope, preview.PreviewID); err != nil {
		t.Fatal(err)
	}
	select {
	case key := <-indexed:
		if key != conn {
			t.Fatal("wrong index refresh")
		}
	case <-ctx.Done():
		t.Fatal("missing index refresh")
	}
	want := ReplyIndex{Forks: []ReplyFork{fork}, Recent: []string{parent, child.SessionID}}
	assertIndex := func() {
		t.Helper()
		got, err := s.ReplyVersions(conn)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("imported index did not round-trip", err)
		}
	}
	assertIndex()
	if _, err := s.PreviewLegacyReplyVersions(ctx, scope); !errors.Is(err, errReplyOccupied) {
		t.Fatal("existing index would be replaced")
	}
	s.Disconnect()
	if _, err := s.ConnectSaved(ctx, fp[:16], false); err != nil {
		t.Fatal("reconnect failed")
	}
	conn, _ = s.PromptConnection()
	assertIndex()
	if err := s.ApplyLegacyReplyVersions(ctx, scope, preview.PreviewID); !errors.Is(err, errDisconnected) || store.writes != 1 {
		t.Fatal("reused a stale connection")
	}
}
