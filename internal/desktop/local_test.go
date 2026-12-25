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
