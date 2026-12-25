package desktop

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

func TestSessionArchiveFailurePreservesDestination(t *testing.T) {
	const id = "one /?&x"
	service := authenticatedHost(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/session.export" || r.URL.Query().Get("sessionId") != id || r.URL.Query().Get("includeDescendants") != "true" {
			t.Error("invalid session tree download")
		}
		w.Header().Set("Content-Type", "application/zip")
		fmt.Fprint(w, "truncated")
	})
	dir := t.TempDir()
	dst := filepath.Join(dir, "session.zip")
	if err := os.WriteFile(dst, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := service.active()
	if err != nil {
		t.Fatal(err)
	}
	saved, err := saveArchive(t.Context(), c, id, dst)
	if saved || err == nil || err.Error() != "session-export/invalid-archive" {
		t.Fatal("invalid ZIP accepted", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := saveArchive(ctx, c, id, dst); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled download committed", err)
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != "original" {
		t.Fatal("user file damaged")
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatal("partial download remained")
	}
}

func TestEngineSessionArchive(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	c, err := dsh.Login(ctx, base, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id, err := c.Create(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	const title = "DSH test archive"
	if err := c.Rename(ctx, id, title); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "session.zip")
	if ok, err := saveArchive(ctx, c, id, dst); err != nil || !ok {
		t.Fatal("session export failed", err)
	}
	stat, err := os.Stat(dst)
	if err != nil || runtime.GOOS != "windows" && stat.Mode().Perm()&0077 != 0 {
		t.Fatal("archive is not private", err)
	}
	archive, err := zip.OpenReader(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	for _, member := range archive.File {
		if strings.HasPrefix(member.Name, "session.") && strings.HasSuffix(member.Name, ".jsonl") {
			f, err := member.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			log, err := io.ReadAll(f)
			if err != nil || !strings.Contains(string(log), id) || !strings.Contains(string(log), title) {
				t.Fatal("unexpected root log", err)
			}
			return
		}
	}
	t.Fatal("missing root session log")
}
