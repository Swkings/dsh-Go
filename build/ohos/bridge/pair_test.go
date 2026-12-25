//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/host"
)

// The independent host and its engine run under a disposable HOME. Only
// the host test fixture can issue pairing links, never the ArkWeb binding.
func TestArkPair(t *testing.T) {
	prefix := os.Getenv("DSH_PREFIX")
	if testing.Short() || prefix == "" || os.Getenv("DSH_ARK_TEST_MODULE") == "" {
		t.Skip("requires the local DSH_PREFIX and the built native addon")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DSH_GO_HOST_HOME", "")
	t.Setenv("DSH_HOME", filepath.Join(home, ".dsh"))
	t.Setenv("DSH_GO_GATEWAY_HOST", "127.0.0.1")
	t.Setenv("DSH_GO_RELAY_URL", "")
	t.Setenv("DSH_GO_RELAY_TOKEN", "")
	bin, err := filepath.Abs(filepath.Join(prefix, "node_modules/@deepseek-ai/dsh/lib/bin.js"))
	if err != nil || os.Symlink(bin, filepath.Join(home, "dsh")) != nil || os.Symlink(node, filepath.Join(home, "node")) != nil {
		t.Fatal("failed to prepare isolated engine")
	}
	cli := func(ctx context.Context, action string) error {
		cmd := exec.CommandContext(ctx, node, "../../../runtime/agent-host/bin/dsh-go-agents.js", action)
		cmd.Env = []string{"HOME=" + home, "PATH=" + home, "DSH_HOME=" + filepath.Join(home, ".dsh"), "DSH_GO_GATEWAY_HOST=127.0.0.1"}
		return cmd.Run()
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		if err := cli(stop, "stop"); err != nil {
			t.Error("isolated host stop", err)
		}
	})
	if err := cli(ctx, "start"); err != nil {
		t.Fatal("isolated host start", err)
	}
	computer, err := host.Ensure(ctx)
	if err != nil {
		t.Fatal("isolated host discovery failed")
	}
	defer computer.Close()
	if state, err := computer.DSH(ctx, "start"); err != nil || !state.Managed || !state.Running {
		t.Fatal("isolated engine did not start")
	}
	for _, remember := range []bool{false, true} {
		view, err := computer.Gateway(ctx, map[string]any{"action": "pair"})
		pair, _ := view["pairing"].(map[string]any)
		link, _ := pair["link"].(string)
		u, parseErr := url.Parse(link)
		if err != nil || parseErr != nil || u.Scheme != "dshgo" || !strings.HasPrefix(u.Query().Get("a"), "127.0.0.1:") || u.Query().Get("r") != "" {
			t.Fatal("expected an isolated loopback pairing")
		}
		in, _ := json.Marshal(map[string]any{"link": link, "remember": remember})
		testAddon(t, string(in))
	}
}
