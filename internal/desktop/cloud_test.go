package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// The account and signaling plane stay on loopback. RPCs go through the
// repository's Node HostTunnel and a real, unconfigured DSH web profile.
func TestCloudEngine(t *testing.T) {
	base, token := testengine.Start(t)
	server := wiretest.Start(t, base, token, true)
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	type object = map[string]any
	user := server.AddAccount(t)
	events := make(chan dsh.Event, 64)
	s := New(func(name string, v any) {
		if name == "chat" {
			select {
			case events <- v.(dsh.Event):
			case <-ctx.Done():
			}
		}
	})
	defer s.ServiceShutdown()
	store := new(memoryStore)
	s.cloud.Store = store
	if err := s.CloudLogin(ctx, server.URL, "Test device", "user@example.test", user.Password); err != nil {
		t.Fatal("login", err)
	}
	state, err := s.CloudState()
	if err != nil || state.User.DeviceID == "" || state.Connected != "" {
		t.Fatal("unexpected login status", err)
	}
	hosts, err := s.CloudHosts(ctx)
	if err != nil || len(hosts) != 1 || hosts[0].Trust != "unpinned" || hosts[0].ID != server.HostID || hosts[0].Fingerprint == "" {
		t.Fatal("host discovery failed", err)
	}
	view, _ := json.Marshal([]any{state, hosts})
	for _, secret := range []string{user.Password, user.Token, server.Config.Token, user.Refresh, token} {
		if bytes.Contains(view, []byte(secret)) {
			t.Fatal("a credential reached the WebView")
		}
	}
	for _, fp := range []string{"", "incorrect"} {
		if _, err = s.ConnectCloud(ctx, server.HostID, fp); err == nil || err.Error() != "HOST_NOT_TRUSTED" || user.Discoveries.Load() != 0 {
			t.Fatal("unconfirmed identity reached the gateway")
		}
	}
	connected, err := s.ConnectCloud(ctx, server.HostID, hosts[0].Fingerprint)
	if err != nil || !connected.DSH || connected.Name != "Fixture" || user.Discoveries.Load() != 1 {
		t.Fatal("cloud tunnel", err)
	}
	if _, err = s.ConnectCloud(ctx, server.HostID, "incorrect"); err == nil || user.Discoveries.Load() != 1 {
		t.Fatal("pinned host accepted a mismatched fingerprint")
	}
	state, err = s.CloudState()
	if err != nil || state.Connected != server.HostID {
		t.Fatal("failed switch replaced the active connection", err)
	}
	hosts, err = s.CloudHosts(ctx)
	if err != nil || len(hosts) != 1 || hosts[0].Trust != "pinned" {
		t.Fatal("identity pin missing", err)
	}
	dir := t.TempDir()
	const sample = "Hello through DSH Remote"
	if err = os.WriteFile(filepath.Join(dir, "sample.txt"), []byte(sample), 0600); err != nil {
		t.Fatal(err)
	}
	value, err := s.Tool(ctx, "workspace/create", object{"request": object{"path": dir}})
	if err != nil {
		t.Fatal("workspace/create", err)
	}
	result, _ := value.(object)
	workspace, _ := result["workspace"].(object)
	wid, _ := workspace["workspaceId"].(string)
	if wid == "" {
		t.Fatal("missing workspace ID")
	}
	id, err := s.Create(ctx, "", wid)
	if err != nil {
		t.Fatal("session/create", err)
	}
	const title = "Cloud Go 集成测试"
	if err = s.Rename(ctx, id, title); err != nil {
		t.Fatal("session/rename", err)
	}
	rows, err := s.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].Title != title || rows[0].SessionID != id {
		t.Fatal("session/list", err)
	}
	value, err = s.Tool(ctx, "workspaceFiles/read", object{"workspaceFileScopeId": id, "path": "sample.txt", "range": object{"offset": 1, "limit": 50}})
	file, _ := value.(object)
	if err != nil || file["text"] != sample {
		t.Fatal("workspaceFiles/read", err)
	}
	if err = s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal("session/follow", err)
	}
	wait := func(kind string) dsh.Event {
		t.Helper()
		for {
			select {
			case e := <-events:
				if e.Type == "error" {
					// The isolated engine sends api-session/error asynchronously
					// after the prompt receipt when no model is configured.
					if strings.HasPrefix(e.Text, "llm-deepseek: no API key for provider") {
						continue
					}
					t.Fatalf("session/follow failed before %s", kind)
				}
				if e.Type == kind && e.SessionID == id {
					return e
				}
			case <-ctx.Done():
				t.Fatalf("timed out waiting for %s", kind)
			}
		}
	}
	snapshot := wait("snapshot")
	if _, err = s.History(ctx, id, snapshot.BeforeSeq); err != nil {
		t.Fatal("session/page", err)
	}
	// No model credential is configured. Verify only the durable user echo.
	const requestID = "ce554329-034a-4abb-94e3-65b88fd58b23"
	if err = s.Send(ctx, id, "test", requestID, nil); err != nil {
		t.Fatal("session/prompt", err)
	}
	entry := wait("append").Message
	if entry == nil || entry.Role != "user" || entry.Text != "test" || entry.RequestID != requestID {
		t.Fatal("missing user prompt receipt")
	}
	if err = s.Cancel(ctx, id); err != nil {
		t.Fatal("session/cancel", err)
	}
	s.Unwatch(watchConnection(t, s))
	if connected.Target == "" {
		t.Fatal("missing connection identity")
	}
	watch, stop := context.WithCancel(ctx)
	stop()
	if err := s.WatchCloud(watch, connected.Target); !errors.Is(err, context.Canceled) {
		t.Fatal("watch cancellation", err)
	}
	if _, err := s.ReconnectCloud(ctx, connected.Target); !errors.Is(err, errPairChanged) {
		t.Fatal("a live connection was replaced", err)
	}
	checkDocument := sharedReconnectFixture(t, s, id)
	done := make(chan error, 1)
	go func() { done <- s.WatchCloud(ctx, connected.Target) }()
	s.cloudSession.Close()
	if err := <-done; err != nil {
		t.Fatal("watch missed the disconnect", err)
	}
	if state, err := s.CloudState(); err != nil || state.Connected != "" || state.RetainedHost != server.HostID {
		t.Fatal("disconnected host lost its draft identity", err)
	}
	if _, err := s.ReconnectCloud(ctx, "another target"); !errors.Is(err, errPairChanged) {
		t.Fatal("cross-host reconnect", err)
	}
	again, err := s.ReconnectCloud(ctx, connected.Target)
	if err != nil || again.Target != connected.Target || !again.DSH {
		t.Fatal("reconnect failed", err)
	}
	checkDocument()
	if err := s.Watch(id, -1, watchConnection(t, s)); err != nil {
		t.Fatal("resume chat", err)
	}
	wait("reset")
	var count int
	for _, m := range wait("snapshot").Messages {
		if m.RequestID == requestID {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one prompt after reconnect, got %d", count)
	}
	s.Unwatch(watchConnection(t, s))
	logout, err := s.CloudLogout(ctx, state.User.DeviceID)
	if err != nil || !logout.Disconnected || !logout.Revoked || !user.Revoked.Load() {
		t.Fatal("device revocation", err)
	}
	if _, err = s.Sessions(ctx); !errors.Is(err, errDisconnected) {
		t.Fatal("session survived logout")
	}
	state, err = s.CloudState()
	if err != nil || state.User.DeviceID != "" || state.Connected != "" || bytes.Contains(store.data, []byte(user.Refresh)) {
		t.Fatal("credentials remained after logout")
	}

	t.Run("expired device needs explicit disconnect", func(t *testing.T) {
		if err := s.CloudLogin(ctx, server.URL, "Test device", "user@example.test", user.Password); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ConnectCloud(ctx, server.HostID, ""); err != nil {
			t.Fatal("pin not restored", err)
		}
		loggedIn, err := s.CloudState()
		if err != nil {
			t.Fatal(err)
		}
		if err = s.CloudRefresh(ctx, loggedIn.User.DeviceID); err == nil || err.Error() != "ACCOUNT_AUTH_REQUIRED" {
			t.Fatal("permanent refusal ignored")
		}
		expired, err := s.CloudState()
		if err != nil || expired.User.DeviceID != "" || expired.Connected != server.HostID {
			t.Fatal("state lost active session")
		}
		if err = s.CloudLogin(ctx, server.URL, "Test device", "user@example.test", user.Password); err == nil {
			t.Fatal("silently replaced account of live session")
		}
		result, err := s.CloudLogout(ctx, "")
		if err != nil || !result.Disconnected {
			t.Fatal("could not close expired session", err)
		}
	})
	t.Run("unrelated direct host survives logout", func(t *testing.T) {
		if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
			t.Fatal("direct connection failed")
		}
		if err := s.CloudLogin(ctx, server.URL, "Test device", "user@example.test", user.Password); err != nil {
			t.Fatal(err)
		}
		loggedIn, err := s.CloudState()
		if err != nil {
			t.Fatal(err)
		}
		result, err := s.CloudLogout(ctx, loggedIn.User.DeviceID)
		if err != nil || result.Disconnected || !result.Revoked {
			t.Fatal("unrelated connection was closed", err)
		}
		if rows, err := s.Sessions(ctx); err != nil || len(rows) != 1 || rows[0].SessionID != id {
			t.Fatal("direct session missing", err)
		}
	})
}
