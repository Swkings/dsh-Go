package host

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// Test the shipped installer and its actual dsh web command. No personal
// profile, credentials or upstream connection is necessary.
func managedWeb(t *testing.T, basePath string, paths ...string) (context.Context, *dsh.Client) {
	t.Helper()
	return managedWebOverlay(t, "", basePath, paths...)
}

func managedWebOverlay(t *testing.T, overlay, basePath string, paths ...string) (context.Context, *dsh.Client) {
	t.Helper()
	prefix := os.Getenv("DSH_PREFIX")
	if prefix == "" {
		t.Skip("DSH_PREFIX is unset, managed web was not run")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	node, root := isolatedHost(t, ctx)
	t.Setenv("DSH_HOME", filepath.Join(filepath.Dir(root), "custom dsh"))
	engine, err := filepath.Abs(filepath.Join(prefix, "node_modules/@deepseek-ai/dsh/lib/bin.js"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DSH_TEST_ENGINE", engine)
	t.Setenv("DSH_TEST_NODE", node)
	t.Setenv("DSH_TEST_OVERLAY", overlay)
	const script = `#!/bin/sh
if [ "$1" = web ] && [ -n "$DSH_TEST_OVERLAY" ]; then shift; set -- web --patch "$DSH_TEST_OVERLAY" "$@"; fi
exec /usr/bin/env -i HOME="$HOME" DSH_HOME="$DSH_HOME" PATH="$PATH" "$DSH_TEST_NODE" "$DSH_TEST_ENGINE" "$@"
`
	if err = os.WriteFile(filepath.Join(filepath.Dir(root), "dsh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	client, err := Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { client.Close() })
	t.Cleanup(func() {
		stop, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := client.DSH(stop, "stop"); err != nil {
			t.Error(err)
		}
		p, _ := localPaths()
		cli := filepath.Join(p.program, "versions", packageHash(), entry)
		if err := p.runHost(stop, node, cli, "stop"); err != nil {
			t.Error(err)
		}
	})
	state, err := client.DSH(ctx, "start")
	if err != nil || !state.Managed || !state.Running {
		t.Fatal("isolated DSH did not start", err)
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", state.Port)
	for _, path := range paths {
		req, _ := http.NewRequestWithContext(ctx, "GET", base+basePath+path, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 401 && res.StatusCode != 403 {
			t.Fatalf("no authentication challenge for %s (%d)", path, res.StatusCode)
		}
	}
	session, err := dsh.Login(ctx, base, state.Token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return ctx, session
}

func TestHostManagedSpeech(t *testing.T) {
	ctx, session := managedWeb(t, "/dsh-go/v1/speech", "", "/tts", "/asr")
	if target, err := session.SpeechCredential(ctx); err != nil || target != "sign-in-required" {
		t.Fatal("speech bridge missing or unexpected credential", err)
	}
}
