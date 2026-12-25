package desktop

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Dart and Go clients have independent identities and pair codes.
// Only compare public fingerprints. Neither device's private key is exported.
func TestDartPairEngine(t *testing.T) {
	config := os.Getenv("DSH_DART_REMOTE_PACKAGES")
	if config == "" {
		t.Skip("DSH_DART_REMOTE_PACKAGES unset, Dart gateway not run")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	// pairFixture replaces PATH with the isolated host directory.
	cmd := exec.CommandContext(ctx, "dart", "--packages="+config, "testdata/pair.dart")
	s, link := pairFixture(t, ctx)
	home := t.TempDir()
	cmd.Env = []string{"HOME=" + home, "USERPROFILE=" + home, "PATH=" + os.Getenv("PATH"), "DART_SUPPRESS_ANALYTICS=true", "CI=true"}
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		input.Close()
		if err := cmd.Wait(); err != nil {
			t.Error("Dart failed to pair or reconnect", err)
		}
	}()
	if _, err := io.WriteString(input, link+"\n"); err != nil {
		t.Fatal("could not pass pairing code")
	}
	var prior struct{ ID, Fingerprint string }
	if json.NewDecoder(output).Decode(&prior) != nil || len(prior.Fingerprint) != 64 || prior.ID != prior.Fingerprint[:16] {
		t.Fatal("invalid Dart pairing receipt")
	}
	next, err := s.Gateway(ctx, map[string]any{"action": "pair"})
	if err != nil {
		t.Fatal("new pairing unavailable")
	}
	pair, _ := next["pairing"].(map[string]any)
	fresh, _ := pair["link"].(string)
	if fresh == "" || fresh == link {
		t.Fatal("expected a new one-time code")
	}
	s.computers = new(memoryStore)
	if _, err := s.ConnectLegacyPair(ctx, fresh, "Go", "", true, prior.Fingerprint); err != nil {
		t.Fatal("Go could not confirm previously paired computer")
	}
	s.Disconnect()
	saved, err := s.SavedComputers()
	if err != nil || len(saved) != 1 || saved[0].ID != prior.ID {
		t.Fatal("saved identity mismatch")
	}
	if _, err := s.ConnectSaved(ctx, prior.ID, false); err != nil {
		t.Fatal("Go reconnect failed")
	}
	if _, err := s.Sessions(ctx); err != nil {
		t.Fatal("paired DSH unavailable")
	}
	s.Disconnect()
	if _, err := io.WriteString(input, "reconnect\n"); err != nil {
		t.Fatal("Dart client exited early")
	}
}
