package desktop

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

func isolatedComputer(t *testing.T) (string, *Service) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("requires isolated Linux HOME")
	}
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "PATH"} {
		t.Setenv(key, home)
	}
	t.Setenv("DSH_GO_HOST_HOME", "")
	t.Setenv("DSH_GO_GATEWAY_HOST", "127.0.0.1")
	t.Setenv("DSH_GO_RELAY_URL", "")
	t.Setenv("DSH_GO_RELAY_TOKEN", "")
	t.Setenv("DSH_HOME", filepath.Join(home, ".dsh"))
	t.Setenv("SHELL", "")
	s := New(func(string, any) {})
	t.Cleanup(func() { s.ServiceShutdown() })
	return home, s
}

func TestExternalHostRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("runs two independent Node processes")
	}
	node, err := exec.LookPath(cmp.Or(os.Getenv("DSH_BUNDLED_NODE"), "node"))
	if err != nil || exec.Command(node, "-e", "process.exit(Number(process.versions.node.split('.')[0]) >= 22 ? 0 : 1)").Run() != nil {
		t.Skip("Node.js 22+ unavailable")
	}
	_, s := isolatedComputer(t)
	t.Setenv("DSH_BUNDLED_NODE", node)
	cli := func(op string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := exec.CommandContext(ctx, node, "../../runtime/agent-host/bin/dsh-go-agents.js", op).Run(); err != nil {
			t.Fatalf("external %s: %v", op, err)
		}
	}
	defer cli("stop")
	list := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		state, err := s.Agent(ctx, "list", map[string]any{"mode": "fast"})
		if err != nil || state["backends"] == nil {
			t.Fatal("agent inventory", err)
		}
	}
	list()
	first, channel := s.local, s.channel
	cli("stop")
	cli("start")
	list()
	if first == s.local || channel == s.channel || channel.Alive() || !s.local.Current() {
		t.Fatal("external restart left a stale local connection")
	}
	if _, err := s.Gateway(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
}

func TestLostLocalMutation(t *testing.T) {
	home, s := isolatedComputer(t)
	var posts atomic.Int32
	token := rand.Text()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing host authentication")
		}
		if r.Method == http.MethodPost {
			posts.Add(1)
			panic(http.ErrAbortHandler)
		}
		fmt.Fprint(w, `{"version":"1","name":"online"}`)
	}))
	defer server.Close()
	data := filepath.Join(home, ".dsh-go", "agents")
	if err := os.MkdirAll(data, 0700); err != nil {
		t.Fatal(err)
	}
	entry, _ := json.Marshal(map[string]string{"url": server.URL, "token": token})
	if err := os.WriteFile(filepath.Join(data, "host.json"), entry, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Gateway(t.Context(), map[string]any{"action": "pair"}); err == nil || err.Error() != "host-offline" {
		t.Fatal("lost reply must surface", err)
	}
	previous := s.local
	state, err := s.Gateway(t.Context(), nil)
	if err != nil || state["name"] != "online" || posts.Load() != 1 || previous == s.local {
		t.Fatal("host not refreshed or pairing replayed", err)
	}
}

// Exercise the shipped installer and supervisor. Only the system login manager
// is replaced, so this cannot change the user's real systemd service.
func TestLocalHostService(t *testing.T) {
	if testing.Short() {
		t.Skip("starts the independent host")
	}
	node, err := exec.LookPath(cmp.Or(os.Getenv("DSH_BUNDLED_NODE"), "node"))
	if err != nil || exec.Command(node, "-e", "process.exit(Number(process.versions.node.split('.')[0]) >= 22 ? 0 : 1)").Run() != nil {
		t.Skip("Node.js 22+ unavailable")
	}
	home, s := isolatedComputer(t)
	t.Setenv("DSH_BUNDLED_NODE", node)
	const systemctl = `#!/bin/sh
case "$2" in
  show-environment|daemon-reload) exit 0 ;;
  is-enabled) test -f "$HOME/enabled" ;;
  enable) : > "$HOME/enabled" ;;
  disable) /bin/rm -f "$HOME/enabled" ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(home, "systemctl"), []byte(systemctl), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	if _, err := s.Agent(ctx, "host-service", nil); err == nil || err.Error() != "host-changed" {
		t.Fatal("offline inspection must not install or start a host", err)
	}
	if _, err := s.Agent(ctx, "list", map[string]any{"mode": "fast"}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s.local != nil {
			stopCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
			defer stop()
			_ = exec.CommandContext(stopCtx, node, "../../runtime/agent-host/bin/dsh-go-agents.js", "stop").Run()
		}
	}()
	channel := s.channel
	call := func(op string, args map[string]any) map[string]any {
		t.Helper()
		data, err := s.Agent(ctx, op, args)
		if err != nil {
			t.Fatal(op, err)
		}
		return data
	}
	state := call("host-service", nil)
	started, ok := state["startedAt"].(float64)
	if !ok || started <= 0 || len(state) != 2 {
		t.Fatal("expected only start time and login-item settings")
	}
	for _, op := range []string{"host-stop", "host-autostart"} {
		if _, err := s.Agent(ctx, op, map[string]any{"startedAt": started - 1, "on": true}); err == nil || err.Error() != "host-changed" {
			t.Fatal("stale confirmation accepted", op, err)
		}
	}
	service := filepath.Join(home, "systemd", "user", "dsh-go-agents.service")
	for _, on := range []bool{true, false, true} {
		args := map[string]any{"startedAt": started, "on": on}
		change := call("host-autostart", args)
		for _, response := range []map[string]any{change, call("host-service", nil)} {
			auto := response["autostart"].(map[string]any)
			if auto["supported"] != true || auto["on"] != on || response["startedAt"] != started {
				t.Fatal("login item readback disagrees with request")
			}
		}
		if _, err := os.Stat(service); (on && err != nil) || (!on && !os.IsNotExist(err)) {
			t.Fatal("unexpected service file state", err)
		}
	}
	args := map[string]any{"startedAt": started}
	if call("host-stop", args)["stopped"] != true || s.local != nil || s.channel != nil || channel.Alive() {
		t.Fatal("stop did not release the local computer")
	}
	if _, err := os.Stat(service); err != nil {
		t.Fatal("stop changed the login item", err)
	}
	if _, err := s.Agent(ctx, "host-stop", args); err == nil || err.Error() != "host-changed" {
		t.Fatal("duplicate stop restarted the supervisor", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".dsh-go", "agents", "host.json")); !os.IsNotExist(err) {
		t.Fatal("host still owns the instance file")
	}
}
