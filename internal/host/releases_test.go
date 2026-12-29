package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/version"
	agenthost "github.com/Swkings/dsh-Go/runtime/agent-host"
)

func TestHostUpdateOffer(t *testing.T) {
	current := release{ID: version.Version, Hash: "prior-release"}
	state := installation{running: current.Hash, installedHost: installedHost{Current: current}}
	if !state.available() {
		t.Fatal("upgrade from pre-build-number release not offered")
	}
	state.Current.ID = version.HostRelease + "0"
	if state.available() {
		t.Fatal("offered a downgrade from a higher build")
	}
}

func TestHostUpgradeAndRollback(t *testing.T) {
	for _, id := range []string{"1.0.0", version.HostRelease} {
		t.Run(id, func(t *testing.T) { verifyHostUpgrade(t, id) })
	}
}

func verifyHostUpgrade(t *testing.T, previousID string) {
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	node, root := isolatedHost(t, ctx)
	old := t.TempDir()
	if err := os.CopyFS(old, agenthost.Files); err != nil {
		t.Fatal(err)
	}
	// A distinct, functioning previous release using the same protocol.
	if err := os.WriteFile(filepath.Join(old, "package.json"), []byte(`{"name":"dsh-go-agent-host","type":"module","version":"0.0.9"}`), 0600); err != nil {
		t.Fatal(err)
	}
	oldCLI := filepath.Join(old, entry)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	p, err := localPaths()
	if err != nil {
		t.Fatal(err)
	}
	previous := func() {
		t.Helper()
		if err := p.runHost(ctx, node, oldCLI, "update", "--id", previousID); err != nil {
			t.Fatal(err)
		}
	}
	previous()
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := p.runHost(stop, node, oldCLI, "stop"); err != nil {
			t.Error(err)
		}
	}()
	c, err := Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	oldHash := c.build
	if oldHash == "" || oldHash == packageHash() {
		t.Fatal("Ensure overwrote the installed version")
	}

	waitFor := func(hash string) map[string]any {
		t.Helper()
		for {
			status, err := Installation(ctx, "host-status", nil)
			if err == nil && status["running"] == hash && status["restarting"] == false {
				return status
			}
			if err != nil && !errors.Is(err, errOffline) {
				t.Fatal(err)
			}
			select {
			case <-time.After(100 * time.Millisecond):
			case <-ctx.Done():
				t.Fatal("supervisor failed to activate expected release")
			}
		}
	}
	if waitFor(oldHash)["available"] != true {
		t.Fatal("missing update offer")
	}
	if _, err := Installation(ctx, "host-update", map[string]any{"id": previousID, "hash": "changed"}); err == nil {
		t.Fatal("stale confirmation accepted")
	}
	expected := map[string]any{"id": previousID, "hash": oldHash}
	update := func() {
		t.Helper()
		status, err := Installation(ctx, "host-update", expected)
		if err != nil {
			t.Fatal(err)
		}
		if status["current"].(release).ID != version.HostRelease || status["previous"].(*release).Hash != oldHash {
			t.Fatal("installer did not retain previous version")
		}
	}
	update()
	if waitFor(packageHash())["available"] != false {
		t.Fatal("current release offered again")
	}

	previous()
	waitFor(oldHash)
	update()
	// Damage only the newly staged CLI in the throwaway home. The unmodified
	// supervisor must detect both early exits and republish its previous build.
	cli := filepath.Join(root, "host", "versions", packageHash(), entry)
	if err := os.WriteFile(cli, []byte("process.exit(1)"), 0600); err != nil {
		t.Fatal(err)
	}
	status := waitFor(oldHash)
	if status["failed"] != packageHash() || status["available"] != false {
		t.Fatal("failed build was not quarantined")
	}
	if _, err := Installation(ctx, "host-update", expected); err == nil {
		t.Fatal("failed build retried")
	}
}

func TestHostRepair(t *testing.T) {
	base := filepath.Join("versions", packageHash())
	t.Run("launcher", func(t *testing.T) { verifyHostRepair(t, filepath.Join(base, entry), "run.mjs") })
	t.Run("speech", func(t *testing.T) { verifyHostRepair(t, filepath.Join(base, "lib/speech.js")) })
	t.Run("companion", func(t *testing.T) { verifyHostRepair(t, filepath.Join(base, "lib/companion/store.js")) })
	t.Run("native", func(t *testing.T) { verifyHostRepair(t, filepath.Join(base, "lib/native/routes.js")) })
}

func verifyHostRepair(t *testing.T, missing ...string) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	node, root := isolatedHost(t, ctx)
	p, err := localPaths()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	const id = version.HostRelease
	if err := p.install(ctx, node, id); err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(p.program, "versions", packageHash(), entry)
	for _, file := range missing {
		if err := os.Remove(filepath.Join(p.program, file)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Ensure(ctx); err == nil || err.Error() != "host-incomplete" {
		t.Fatal("missing local release must wait for explicit repair")
	}
	status, err := Installation(ctx, "host-status", nil)
	if err != nil || status["repairable"] != true {
		t.Fatal("repair not offered", err)
	}
	args := map[string]any{"id": id, "hash": packageHash()}
	if _, err := Installation(ctx, "host-update", args); err == nil {
		t.Fatal("an update request must not authorize repairs")
	}
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := p.runHost(stop, node, cli, "stop"); err != nil {
			t.Error(err)
		}
	}()
	status, err = Installation(ctx, "host-repair", args)
	if err != nil || status["running"] != packageHash() || status["current"].(release).ID != id {
		t.Fatal("repair did not restore the original release", err)
	}
	if _, err := Installation(ctx, "host-repair", args); err == nil {
		t.Fatal("running host must not be reinstalled")
	}
}
