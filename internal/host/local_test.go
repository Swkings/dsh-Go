package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestHostVersionOrdering(t *testing.T) {
	if newer("1.0.9", "1.0.9+1") || newer("1.0.9", "1.0.10") || !newer("1.0.10", "1.0.9+12161200") {
		t.Fatal("installed version must be ordered by numeric release and build")
	}
}

func TestHostCredentials(t *testing.T) {
	file := filepath.Join(t.TempDir(), "host.json")
	write := func(endpoint string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"url": endpoint, "token": "test-only"})
		if err := os.WriteFile(file, body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("http://example.com:1848")
	if _, err := discover(t.Context(), file); err == nil {
		t.Fatal("non-loopback endpoint accepted")
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-only" {
			t.Error("missing authorization")
		}
		switch r.URL.Path {
		case "/dsh-go/v1/agent-host":
			fmt.Fprint(w, `{"v":1,"version":"1"}`)
		case "/dsh-go/v1/dsh":
			fmt.Fprint(w, `{"installed":true,"running":true,"port":1234,"token":"test-only"}`)
		case "/dsh-go/v1/gateway":
			if r.Method == "POST" {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"code":"bad-link","message":"test-only"}}`)
				return
			}
			fmt.Fprint(w, `{"name":"ok","token":"test-only","relay":{"hasToken":true,"token":"test-only"},"devices":[{"name":"ok","token":"test-only"}],"pairing":{"link":"test-only","expires":1234}}`)
		}
	}))
	defer s.Close()
	write(s.URL)
	c, err := discover(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	dsh, err := c.DSH(t.Context(), "")
	if err != nil || dsh.Token != "test-only" || !dsh.Running {
		t.Fatal("missing DSH login", err)
	}
	state, err := c.Gateway(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	view, err := json.Marshal([]any{state, dsh})
	if err != nil || strings.Contains(string(view), "test-only") {
		t.Fatal("credential returned to webview")
	}
	if _, err := c.Gateway(t.Context(), map[string]any{"action": "join"}); err == nil || err.Error() != "bad-link" {
		t.Fatal("expected stable gateway error without host diagnostic")
	}
}

func isolatedHost(t *testing.T, ctx context.Context) (node, root string) {
	t.Helper()
	if runtime.GOOS != "linux" || testing.Short() {
		t.Skip("requires isolated Linux HOME")
	}
	node, err := nodeExecutable(ctx)
	if err != nil {
		t.Skip("Node.js 22+ unavailable")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("DSH_GO_HOST_HOME", "")
	t.Setenv("DSH_BUNDLED_NODE", node)
	t.Setenv("DSH_GO_GATEWAY_HOST", "127.0.0.1")
	t.Setenv("DSH_GO_RELAY_URL", "")
	t.Setenv("DSH_GO_RELAY_TOKEN", "")
	t.Setenv("DSH_HOME", filepath.Join(home, ".dsh"))
	t.Setenv("PATH", home)
	t.Setenv("SHELL", "")
	root = filepath.Join(home, ".dsh-go")
	return node, root
}

// Run the shipped installer, supervisor, HTTP routes, socket and hive under
// a throwaway home. No global services, firewall rules or agent logins.
func TestLocalHost(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	node, root := isolatedHost(t, ctx)
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Symlink(node, "local-node"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DSH_BUNDLED_NODE", "./local-node")
	t.Setenv("DSH_GO_HOST_HOME", " custom host ")
	data := filepath.Join(root, "agents")
	if err := os.MkdirAll(filepath.Join(data, "hive"), 0700); err != nil {
		t.Fatal(err)
	}
	row := fmt.Sprintf(`{"room":"sample","record":{"id":"r1","time":%d,"at":[1,"test"],"by":"you","open":{"title":"Example","cwd":"~"}}}`, time.Now().UnixMilli())
	if err := os.WriteFile(filepath.Join(data, "hive", "rooms.jsonl"), []byte(row+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	c, err := Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	defer func() {
		stopCtx, stop := context.WithTimeout(context.Background(), 7*time.Second)
		defer stop()
		if _, err := c.request(stopCtx, "agent-host", map[string]any{"action": "stop"}); err != nil {
			t.Error(err)
		}
		for stopCtx.Err() == nil {
			if _, err := os.Stat(filepath.Join(data, "host.json")); errors.Is(err, os.ErrNotExist) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Error("test host did not exit")
	}()
	if _, err := os.Stat(filepath.Join(dir, "custom host", "versions", packageHash(), entry)); err != nil {
		t.Fatal(err)
	}
	again, err := Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	again.Close()
	if again.endpoint != c.endpoint || c.Version() == "" {
		t.Fatal("did not reuse installed host")
	}
	if _, err := c.DSH(ctx, ""); err != nil {
		t.Fatal(err)
	}
	pair, err := c.Gateway(ctx, map[string]any{"action": "pair"})
	if err != nil || pick(pair["pairing"], "link")["link"] == nil {
		t.Fatal("could not pair:", err)
	}
	if state, err := c.Gateway(ctx, map[string]any{"action": "cancel"}); err != nil || state["listening"] != false {
		t.Fatal("could not cancel pairing:", err)
	}
	push := make(chan map[string]any, 16)
	ch, err := c.Agents(ctx, func(data map[string]any) { push <- data })
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	call := func(op string, args map[string]any) map[string]any {
		t.Helper()
		out, err := ch.Call(ctx, op, args)
		if err != nil {
			t.Fatalf("call %s: %v", op, err)
		}
		return out
	}
	if call("list", map[string]any{"mode": "fast"})["backends"] == nil {
		t.Fatal("expected agent inventory")
	}
	if _, err := ch.Call(ctx, "cancel", nil); err == nil || err.Error() != "missing-turn-target" {
		t.Fatal("cancellation must name the observed turn")
	}
	if _, err := ch.Call(ctx, "attach", map[string]any{"key": "missing"}); err == nil || err.Error() != "not-live" {
		t.Fatal("missing session should be rejected", err)
	}
	call("hive-watch", map[string]any{"watch": "w"})
	call("hive-room", map[string]any{"watch": "w", "room": "sample"})
	next := func(key string) {
		t.Helper()
		for {
			select {
			case event := <-push:
				if event["name"] != "t/sample" {
					continue
				}
				for _, item := range event["entries"].([]any) {
					if item.(map[string]any)[key] != nil {
						return
					}
				}
			case <-ctx.Done():
				t.Fatal("no hive entry for", key)
			}
		}
	}
	next("open")
	call("room-add", map[string]any{"room": "sample", "title": "Test review"})
	next("add")
	checkRemoteClient(t, ctx, c)
	call("hive-stop", map[string]any{"watch": "w"})
}
