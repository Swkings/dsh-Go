//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func message(t *testing.T, b *bridge, name string, args ...any) []byte {
	t.Helper()
	method := b.bindings.Get(&application.CallOptions{MethodName: "github.com/Swkings/dsh-Go/internal/desktop.Service." + name})
	if method == nil {
		t.Fatal("missing binding", name)
	}
	payload, err := json.Marshal(map[string]any{"id": name, "method": method.ID, "args": args})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestCancelOrCloseDuringLogin(t *testing.T) {
	for _, operation := range []string{"cancel", "close"} {
		t.Run(operation, func(t *testing.T) {
			started, stopped := make(chan struct{}), make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				close(started)
				<-r.Context().Done()
				close(stopped)
			}))
			defer server.Close()
			b, err := open(func([]byte) { t.Error("unexpected reply after cancellation") })
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if b.emit != nil {
					b.close()
				}
			}()
			login := message(t, b, "Connect", server.URL+"/?token=test")
			if !b.send(login) || b.send(login) {
				t.Fatal("pending request id was not unique")
			}
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("login not started")
			}
			if operation == "close" {
				b.close()
				if b.send(login) {
					t.Fatal("a closed view accepted a call")
				}
			} else if !b.send([]byte(`{"cancel":"Connect"}`)) {
				t.Fatal("cancellation rejected")
			}
			select {
			case <-stopped:
			case <-time.After(5 * time.Second):
				t.Fatal("login request was not canceled")
			}
			b.calls.Wait()
		})
	}
}

// Run the generated TypeScript method IDs through both N-API and Wails.
// The launch URL is passed over stdin, outside argv, logs and the filesystem.
func testAddon(t *testing.T, launch string) {
	t.Helper()
	module := os.Getenv("DSH_ARK_TEST_MODULE")
	if module == "" {
		t.Skip("run wails3 task ohos:check to build the native addon")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "../addon.test.cjs", module)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	cmd.Stdin = strings.NewReader(launch)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("N-API test failed: %v\n%s", err, out)
	}
}

func TestArkChannel(t *testing.T) { testAddon(t, "") }

func TestArkEngine(t *testing.T) {
	base, token := testengine.Start(t)
	testAddon(t, base+"/?token="+url.QueryEscape(token))
}
