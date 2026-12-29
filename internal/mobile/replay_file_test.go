//go:build unix

package mobile

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestIOSReplayDocument(t *testing.T) {
	raw := replayFixture(t)
	file := filepath.Join(t.TempDir(), "Local replay.dshgo")
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if data, err := readReplayDocument(file); err != nil || !bytes.Equal(data, raw) {
		t.Fatal("changed original replay", err)
	}
}

func TestIOSReplayFileLimits(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "local.dshgo")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "alias.dshgo")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{dir, link, filepath.Join(dir, "missing.dshgo")} {
		if data, err := readReplayDocument(path); data != nil || !errors.Is(err, errReplayRead) {
			t.Fatal("accepted link, directory or missing source", err)
		}
	}
	if err := os.Truncate(file, replayFileLimit); err != nil {
		t.Fatal(err)
	}
	if data, err := readReplayDocument(file); err != nil || len(data) != replayFileLimit {
		t.Fatal("failed to read exact limit", err)
	}
	if err := os.Truncate(file, replayFileLimit+1); err != nil {
		t.Fatal(err)
	}
	if data, err := readReplayDocument(file); data != nil || err == nil || err.Error() != "share/too-large" {
		t.Fatal("returned a truncated file", err)
	}
}
