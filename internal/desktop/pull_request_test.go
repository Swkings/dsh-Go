package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/testengine"
	"github.com/Swkings/dsh-Go/internal/workshop"
)

type pullTransport func(*http.Request) (*http.Response, error)

func (f pullTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type pullVault struct{ data []byte }

func (v *pullVault) Read() ([]byte, error) { return v.data, nil }
func (v *pullVault) Write(b []byte) error  { v.data = b; return nil }
func (v *pullVault) Delete() error         { v.data = nil; return nil }

func TestEnginePullRequest(t *testing.T) {
	base, token := testengine.Start(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	s := NewWithPlatform(nil, nil, Platform{})
	defer s.ServiceShutdown()
	connect := func() {
		if _, err := s.Connect(ctx, base+"/?token="+url.QueryEscape(token)); err != nil {
			t.Fatal(err)
		}
	}
	connect()
	repo := t.TempDir()
	cmd := exec.Command("git", "init", "--quiet", "--initial-branch=feat/x", repo)
	cmd.Env = []string{"HOME=" + repo, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "PATH=" + os.Getenv("PATH")}
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		file := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(".git/config", "[remote \"origin\"]\n url = https://fixture:private@github.com/octo/app.git\n")
	write("project/README", "private file")
	id, err := s.Create(ctx, filepath.Join(repo, "project"), "")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.pulls.api.Transport = pullTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || req.URL.Host != "api.github.com" || req.URL.Path != "/repos/octo/app/pulls" ||
			req.URL.Query().Get("head") != "octo:feat/x" || strings.Contains(req.URL.String(), "private") {
			t.Fatal("unsafe request")
		}
		w := httptest.NewRecorder()
		if req.Header.Get("Authorization") != "" {
			w.WriteHeader(401)
		} else {
			w.WriteString(`[{"number":17,"state":"closed","merged_at":"2026-10-10","head":{"label":"octo:feat/x","ref":"feat/x"},"base":{"ref":"main"}}]`)
		}
		return w.Result(), nil
	})
	read := func(key string) PullRequestView {
		view, err := s.ReadPullRequest(ctx, id, key)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(view)
		if strings.Contains(string(data), "private") || strings.Contains(string(data), "fixture") {
			t.Fatal("private data exposed")
		}
		return view
	}
	view := read("")
	if view.Repo != "octo/app" || view.Branch != "feat/x" || view.CanLogin || view.Scope == "" || view.Result != nil || calls != 0 {
		t.Fatal("checkout preview unavailable or contacted GitHub")
	}
	res := read(view.Scope).Result
	if res == nil || res.Pull == nil || res.Pull.State != "merged" || calls != 1 {
		t.Fatal("missing merged PR")
	}
	write(".git/HEAD", "ref: refs/heads/other\n")
	if changed := read(view.Scope); changed.Branch != "other" || changed.Result != nil || calls != 1 {
		t.Fatal("sent a changed branch")
	}
	write(".git/HEAD", "ref: refs/heads/feat/x\n")
	connect()
	if changed := read(view.Scope); changed.Scope == view.Scope || changed.Result != nil || calls != 1 {
		t.Fatal("reused previous connection")
	}
	memory := &pullVault{data: []byte(`{"ID":7,"Login":"reader","Token":"fixture","Worker":"https://go.chimneys.ai","Account":"https://github.com"}`)}
	s.pulls.account = workshop.NewPullAccount(memory)
	view = read("")
	if !view.CanLogin || view.Login != "reader" {
		t.Fatal("missing private identity")
	}
	denied := read(view.Scope)
	if denied.Result == nil || denied.Result.Failure != "unauthorized" || denied.Login != "" || memory.data != nil {
		t.Fatal("revoked login retained")
	}
	write("tree/.git", "gitdir: ../.git/worktrees/first\n")
	write(".git/worktrees/first/HEAD", "ref: refs/heads/tree\n")
	write(".git/worktrees/first/commondir", "../..\n")
	id, err = s.Create(ctx, filepath.Join(repo, "tree"), "")
	if err != nil {
		t.Fatal(err)
	}
	if linked := read(""); linked.Branch != "tree" || linked.Repo != "octo/app" {
		t.Fatal("linked worktree not resolved")
	}
}
