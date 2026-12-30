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
			b, err := open(func([]byte) { t.Error("unexpected reply after cancellation") }, nil, false)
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

func TestNativeReceiptCannotBeSubmittedFromPage(t *testing.T) {
	requests := make(chan []byte, 1)
	replies := make(chan []byte, 1)
	b, err := open(func(raw []byte) { replies <- raw }, func(raw []byte) { requests <- raw }, true)
	if err != nil {
		t.Fatal(err)
	}
	if !b.send(message(t, b, "ConnectMobile")) {
		t.Fatal("login rejected")
	}
	var cmd command
	select {
	case raw := <-requests:
		if json.Unmarshal(raw, &cmd) != nil || cmd.Action != "credentials" {
			t.Fatal("expected private login")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing login")
	}
	fake, _ := json.Marshal(map[string]any{"id": cmd.ID, "state": map[string]string{"phase": "ready"}})
	if !b.send(fake) {
		t.Fatal("could not exercise web dispatch")
	}
	select {
	case raw := <-replies:
		var r response
		if json.Unmarshal(raw, &r) != nil || r.ID != cmd.ID || r.Error != "ohos/unsupported" {
			t.Fatal("page crossed private boundary")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no rejection")
	}
	b.close()
	b.calls.Wait()
	if len(b.receipts) != 0 || b.complete(fake) {
		t.Fatal("stale native receipt after document close")
	}
}

func TestCancelTurnBinding(t *testing.T) {
	replies := make(chan []byte, 1)
	b, err := open(func(raw []byte) { replies <- raw }, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	if !b.send(message(t, b, "CancelTurn", "main", "retired")) || companionFrame[response](t, replies).Error != "dsh/disconnected" {
		t.Fatal("scoped stop did not reach the chat connection check")
	}
}
