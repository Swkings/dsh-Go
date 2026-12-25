// Package testengine starts an isolated real DSH web server for integration tests.
package testengine

import (
	"bufio"
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

// Start uses the engine installed under DSH_PREFIX and the Node executable
// on PATH. Only the test process sees the launch URL.
func Start(t *testing.T, extra ...string) (baseURL, token string) {
	t.Helper()
	prefix := os.Getenv("DSH_PREFIX")
	if prefix == "" {
		t.Skip("DSH_PREFIX is unset, real DSH was not run")
	}
	entry, err := filepath.Abs(filepath.Join(prefix, "node_modules", "@deepseek-ai", "dsh", "lib", "bin.js"))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	args := append([]string{entry, "web"}, extra...)
	cmd := exec.CommandContext(ctx, "node", append(args, "--host", "127.0.0.1", "--port", "0", "--no-open")...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "DSH_HOME=" + filepath.Join(home, ".dsh"), "PATH=" + os.Getenv("PATH")}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Wait() })
	ready := make(chan *url.URL, 1)
	go func() {
		defer close(ready)
		scanner := bufio.NewScanner(out)
		launch := regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+/\?token=[^\s&\x1b]+`)
		for scanner.Scan() {
			match := launch.FindString(scanner.Text())
			if match == "" {
				continue
			}
			if u, err := url.Parse(match); err == nil && u.Query().Get("token") != "" {
				ready <- u
				_, _ = io.Copy(io.Discard, out)
				return
			}
		}
	}()
	select {
	case u := <-ready:
		if u == nil {
			t.Fatal("dsh web exited before publishing its launch URL. Check DSH_PREFIX and node --version")
		}
		return u.Scheme + "://" + u.Host, u.Query().Get("token")
	case <-time.After(30 * time.Second):
		t.Fatal("dsh web did not start within 30 seconds")
	}
	return "", ""
}
