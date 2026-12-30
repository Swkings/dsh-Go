package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/pulls"
	"github.com/Swkings/dsh-Go/internal/workshop"
)

type pullState struct {
	mu       sync.Mutex
	account  *workshop.PullAccount
	api      pulls.Client
	identity [32]byte
}

type PullRequestView struct {
	Repo     string        `json:"repo"`
	Branch   string        `json:"branch"`
	Bases    []string      `json:"bases,omitempty"`
	Scope    string        `json:"scope"`
	CanLogin bool          `json:"canLogin"`
	Login    string        `json:"login"`
	Result   *pulls.Result `json:"result,omitempty"`
}

var errCheckout = errors.New("dsh/pull-workspace")

func checkout(ctx context.Context, c *dsh.Client, id string) (pulls.Checkout, error) {
	rows, err := c.Sessions(ctx)
	if err != nil {
		return pulls.Checkout{}, errCheckout
	}
	var cwd string
	for _, session := range rows {
		if session.SessionID == id {
			cwd = session.Cwd
			break
		}
	}
	if cwd == "" {
		return pulls.Checkout{}, errCheckout
	}
	return pulls.Read(cwd, func(file string) (string, error) {
		res, err := c.Call(ctx, "workspaceFiles/read", map[string]any{
			"workspaceFileScopeId": id, "path": file,
			"range": map[string]any{"offset": 1, "limit": 2000},
		})
		if remote, ok := errors.AsType[*dsh.RemoteError](err); ok && strings.HasPrefix(remote.Code, "workspace-file/") {
			return "", nil
		}
		page, _ := res.(map[string]any)
		text, ok := page["text"].(string)
		if err != nil || !ok {
			return "", errCheckout
		}
		return text, nil
	})
}

// A branch or Host switch returns a new preview. GitHub is contacted only
// after the user has seen which repository, branch and identity will be used.
func (s *Service) ReadPullRequest(ctx context.Context, id, scope string) (PullRequestView, error) {
	var empty PullRequestView
	c, connection, err := s.clientConnection()
	if err != nil {
		return empty, err
	}
	git, err := checkout(ctx, c, id)
	if err != nil {
		return empty, err
	}
	p := &s.pulls
	p.mu.Lock()
	defer p.mu.Unlock()
	current := func() bool {
		client, _, err := s.clientConnection()
		return err == nil && client == c && ctx.Err() == nil
	}
	if !current() {
		return empty, errDisconnected
	}
	login, token, err := p.account.Credentials()
	if err != nil {
		return empty, err
	}
	identity := sha256.Sum256([]byte(token))
	if identity != p.identity {
		p.api = pulls.Client{Transport: p.api.Transport}
		p.identity = identity
	}
	view := PullRequestView{Repo: git.Head, Branch: git.Branch, Bases: git.Bases, CanLogin: p.account != nil, Login: login}
	if git.Head == "" {
		return view, nil
	}
	branch := git
	branch.SHA = "" // New commits on a previously confirmed branch can refresh.
	key, _ := json.Marshal([]any{connection, id, branch, login})
	view.Scope = fmt.Sprintf("%x", sha256.Sum256(key))
	if scope != view.Scope {
		return view, nil
	}
	result := p.api.Find(ctx, git, token)
	if !current() {
		return empty, errDisconnected
	}
	if result.Failure == pulls.Unauthorized.Error() && login != "" {
		if _, err := s.changePullAccount(ctx, "logout", login, false); err != nil {
			return empty, err
		}
		view.Login = ""
		view.Scope = ""
	}
	view.Result = &result
	return view, nil
}

func (s *Service) PullAccount(ctx context.Context, action, id string, consent bool) (map[string]any, error) {
	s.pulls.mu.Lock()
	defer s.pulls.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return s.changePullAccount(ctx, action, id, consent)
}

func (s *Service) changePullAccount(ctx context.Context, action, id string, consent bool) (map[string]any, error) {
	p := &s.pulls
	response, err := p.account.Change(ctx, &s.workshop, action, id, consent)
	if err == nil && response["ok"] == true && action != "cancel" {
		p.api = pulls.Client{Transport: p.api.Transport}
		p.identity = [32]byte{}
	}
	return response, err
}
