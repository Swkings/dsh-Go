package desktop

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Both the Agent Host and the DSH process it launches are the production CLI.
// Only this private HOME is paired, and its gateway advertises loopback.
func pairFixture(t *testing.T, ctx context.Context) (*Service, string) {
	t.Helper()
	prefix := os.Getenv("DSH_PREFIX")
	if testing.Short() || prefix == "" {
		t.Skip("requires local DSH_PREFIX and Node")
	}
	node, err := exec.LookPath(cmp.Or(os.Getenv("DSH_BUNDLED_NODE"), "node"))
	if err != nil {
		t.Fatal(err)
	}
	dsh, err := filepath.Abs(filepath.Join(prefix, "node_modules", "@deepseek-ai", "dsh", "lib", "bin.js"))
	if err != nil {
		t.Fatal(err)
	}
	home, s := isolatedComputer(t)
	if err := os.Symlink(dsh, filepath.Join(home, "dsh")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(node, filepath.Join(home, "node")); err != nil {
		t.Fatal(err)
	}
	cli := func(ctx context.Context, op string) error {
		cmd := exec.CommandContext(ctx, node, "../../runtime/agent-host/bin/dsh-go-agents.js", op)
		cmd.Env = []string{"HOME=" + home, "PATH=" + home, "DSH_HOME=" + filepath.Join(home, ".dsh"), "DSH_GO_GATEWAY_HOST=127.0.0.1"}
		return cmd.Run()
	}
	t.Cleanup(func() {
		s.Disconnect()
		stop, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if err := cli(stop, "stop"); err != nil {
			t.Error("stop test host", err)
		}
	})
	if err := cli(ctx, "start"); err != nil {
		t.Fatal("start test host", err)
	}
	state, err := s.Engine(ctx, "start")
	if err != nil || !state.Managed || !state.Running {
		t.Fatal("start test engine", err)
	}
	gateway, err := s.Gateway(ctx, map[string]any{"action": "pair"})
	if err != nil {
		t.Fatal(err)
	}
	pair, _ := gateway["pairing"].(map[string]any)
	link, _ := pair["link"].(string)
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "dshgo" || !strings.HasPrefix(u.Query().Get("a"), "127.0.0.1:") || u.Query().Get("r") != "" {
		t.Fatal("gateway did not offer local pairing")
	}
	return s, link
}

func TestConnectPairEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	s, link := pairFixture(t, ctx)
	events := make(chan any, 1)
	feed := make(chan map[string]any, 16)
	s.emit = func(key string, v any) {
		if key == "agent" {
			select {
			case feed <- v.(map[string]any):
			case <-ctx.Done():
			}
			return
		}
		if key != "tool:work" {
			return
		}
		select {
		case events <- v:
		case <-ctx.Done():
		}
	}
	connection, err := s.ConnectPair(ctx, link, "Desktop integration", "", false)
	if err != nil {
		t.Fatal("connection to paired host failed", err)
	}
	if _, err := s.Sessions(ctx); err != nil {
		t.Fatal("session list failed")
	}
	peer, err := s.Agent(ctx, "paired-info", nil)
	if err != nil || peer["name"] != connection.Name || peer["id"] == nil {
		t.Fatal("paired endpoint not published", err)
	}
	remote := func(op string, args map[string]any) (map[string]any, error) {
		return s.Agent(ctx, "paired", map[string]any{"id": peer["id"], "op": op, "args": args})
	}
	if _, err := remote("host-update", nil); err == nil || err.Error() != "gateway/unsupported-operation" {
		t.Fatal("remote host upgrade was not rejected")
	}
	if list, err := remote("list", map[string]any{"mode": "fast"}); err != nil || list["backends"] == nil {
		t.Fatal("paired agent inventory unavailable", err)
	}
	checkAgentContextRoutes(t, remote)
	if _, err := remote("hive-watch", map[string]any{"watch": "observer"}); err != nil {
		t.Fatal("paired hive unavailable", err)
	}
	timer := time.NewTimer(8 * time.Second)
	defer timer.Stop()
watch:
	for {
		select {
		case e := <-feed:
			if e["paired"] != peer["id"] {
				t.Fatal("unscoped paired feed")
			}
			frame, _ := e["data"].(map[string]any)
			if frame["op"] == "hive" && frame["watch"] == "observer" && frame["name"] == "hive" {
				break watch
			}
		case <-timer.C:
			t.Fatal("no paired hive snapshot")
		}
	}
	if s.channel != nil {
		t.Fatal("paired commands used the local channel")
	}
	firstChannel := s.paired.channel
	if err := s.Subscribe("work", "workspace/follow", nil); err != nil {
		t.Fatal(err)
	}
	select {
	case raw := <-events:
		event, _ := raw.(map[string]any)
		frame, _ := event["value"].(map[string]any)
		if frame["type"] != "baseline" {
			t.Fatal("missing workspace baseline")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	s.Unsubscribe("work")
	dir := t.TempDir()
	want := make([]byte, (1<<20)+17)
	rand.Read(want)
	if err := os.WriteFile(filepath.Join(dir, "large.bin"), want, 0600); err != nil {
		t.Fatal(err)
	}
	view, err := s.Tool(ctx, "workspace/create", map[string]any{"request": map[string]any{"path": dir}})
	if err != nil {
		t.Fatal("workspace creation failed", err)
	}
	workspace := view.(map[string]any)["workspace"].(map[string]any)["workspaceId"].(string)
	id, err := s.Create(ctx, "", workspace)
	if err != nil {
		t.Fatal("create session", err)
	}
	client, err := s.active()
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "download.bin")
	if ok, err := saveDownload(ctx, client, id, "large.bin", target); !ok || err != nil {
		t.Fatal("gateway download failed", err)
	}
	if data, err := os.ReadFile(target); err != nil || !bytes.Equal(data, want) {
		t.Fatal("file did not survive multiple flow-control windows")
	}
	if ok, err := saveArchive(ctx, client, id, filepath.Join(t.TempDir(), "archive.zip")); err != nil || !ok {
		t.Fatal("session log export failed over paired transport", err)
	}
	s.Disconnect()
	if firstChannel.Alive() {
		t.Fatal("paired channel survived disconnect")
	}
	if _, err := remote("list", nil); err == nil || err.Error() != "gateway/pair-required" {
		t.Fatal("disconnected paired commands reached a different host")
	}
	if _, err := s.Sessions(ctx); !errors.Is(err, errDisconnected) {
		t.Fatal("pairing session was not released")
	}
	again, err := s.ConnectPair(ctx, "", "Desktop integration", "", false)
	if err != nil || again != connection || !again.DSH {
		t.Fatal("could not reconnect to the same device", err)
	}
	rows, err := s.Sessions(ctx)
	if err != nil || len(rows) != 1 || rows[0].SessionID != id {
		t.Fatal("same session not found after reconnect", err)
	}
	if _, err := remote("permission", nil); !errors.Is(err, errPairChanged) {
		t.Fatal("approval from a previous connection was not rejected")
	}
	peer, err = s.Agent(ctx, "paired-info", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := remote("list", map[string]any{"mode": "fast"}); err != nil {
		t.Fatal("remote agent reconnect", err)
	}
	s.Disconnect()
	gateway, err := s.Gateway(ctx, nil)
	devices, _ := gateway["devices"].([]any)
	if err != nil || len(devices) != 1 {
		t.Fatal("same-process reconnect must retain just one paired device")
	}
	device := devices[0].(map[string]any)
	removed, err := s.Gateway(ctx, map[string]any{"action": "remove", "id": device["id"]})
	if err != nil || removed["listening"] != false {
		t.Fatal("test gateway remained open after removing its only device", err)
	}
	if _, err := s.ConnectPair(ctx, "", "Desktop integration", "", false); err == nil {
		t.Fatal("reconnected after device removal")
	}
}
