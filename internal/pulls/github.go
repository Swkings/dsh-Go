package pulls

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

var (
	notFound     = errors.New("not-found")
	Unauthorized = errors.New("unauthorized")
	unavailable  = errors.New("unavailable")
	limited      = errors.New("rate-limited")
)

type cached struct {
	key, tag string
	body     []byte
}

// A client lives for one signed-in identity. Access is serialized by its
// owner; no response body or validator is persisted across account changes.
type Client struct {
	Transport http.RoundTripper
	cache     []cached
}

type lookup struct {
	*Client
	ctx       context.Context
	token     string
	remaining int
	reset     int64
}

type Result struct {
	Pull    *Status `json:"pull,omitempty"`
	Failure string  `json:"failure,omitempty"`
	RetryAt int64   `json:"retryAt,omitempty"`
}

func (c *Client) Find(ctx context.Context, git Checkout, token string) Result {
	q := lookup{Client: c, ctx: ctx, token: token, remaining: 60}
	status, err := q.find(git)
	result := Result{Pull: status}
	if err != nil {
		result.Failure = err.Error()
	}
	if err == limited || q.remaining < 10 {
		result.RetryAt = q.reset
	}
	return result
}

func sameOrigin(req *http.Request, via []*http.Request) error {
	if len(via) > 2 || req.URL.Scheme != "https" || req.URL.Host != "api.github.com" || req.URL.User != nil {
		return http.ErrUseLastResponse
	}
	return nil
}

func (q *lookup) get(repo, route string, dst any) error {
	address := "https://api.github.com/repos/" + repo + route
	req, err := http.NewRequestWithContext(q.ctx, http.MethodGet, address, nil)
	if err != nil {
		return unavailable
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "dsh-go")
	if q.token != "" {
		req.Header.Set("Authorization", "Bearer "+q.token)
	}
	index := slices.IndexFunc(q.cache, func(c cached) bool { return c.key == address })
	if index >= 0 {
		req.Header.Set("If-None-Match", q.cache[index].tag)
	}
	client := http.Client{Transport: q.Transport, Timeout: 20 * time.Second, CheckRedirect: sameOrigin}
	res, err := client.Do(req)
	if err != nil {
		return unavailable
	}
	defer res.Body.Close()
	if count, err := strconv.Atoi(res.Header.Get("X-RateLimit-Remaining")); err == nil {
		q.remaining = count
	}
	if reset, err := strconv.ParseInt(res.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		q.reset = reset * 1000
	}
	const limit = 8 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(body) > limit {
		return unavailable
	}
	switch res.StatusCode {
	case 304:
		if index < 0 {
			return unavailable
		}
		body = q.cache[index].body
	case 200:
	case 401:
		return Unauthorized
	case 404:
		return notFound
	case 403, 429:
		if seconds, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil {
			q.reset = time.Now().Add(time.Duration(seconds) * time.Second).UnixMilli()
			return limited
		}
		if res.StatusCode == 429 || q.remaining == 0 {
			return limited
		}
		if strings.Contains(strings.ToLower(string(body)), "secondary rate limit") {
			q.reset = time.Now().Add(time.Minute).UnixMilli()
			return limited
		}
		return notFound
	default:
		return unavailable
	}
	if json.Unmarshal(body, dst) != nil {
		return unavailable
	}
	if res.StatusCode == 200 {
		if index >= 0 {
			q.cache = slices.Delete(q.cache, index, index+1)
		}
		if tag := res.Header.Get("ETag"); tag != "" {
			q.cache = append(q.cache, cached{address, tag, body})
			var bytes int
			for i := len(q.cache) - 1; i >= 0; i-- {
				bytes += len(q.cache[i].body)
				if len(q.cache)-i > 64 || bytes > limit {
					q.cache = slices.Delete(q.cache, 0, i+1)
					break
				}
			}
		}
	}
	return nil
}

type pull struct {
	repo         string
	Number       int
	Title, State string
	Draft        bool
	Merged       *string   `json:"merged_at"`
	Updated      time.Time `json:"updated_at"`
	Head         struct{ Label, Ref, SHA string }
	Base         struct{ Ref string }
	Reviewers    []struct{} `json:"requested_reviewers"`
	Teams        []struct{} `json:"requested_teams"`
	Mergeable    string     `json:"mergeable_state"`
}

func (p pull) route() string { return "/pulls/" + strconv.Itoa(p.Number) }

func (q *lookup) detail(repo string, number int) (pull, error) {
	p := pull{repo: repo}
	if err := q.get(repo, "/pulls/"+strconv.Itoa(number), &p); err != nil {
		return p, err
	}
	if p.Number != number || number <= 0 {
		return p, unavailable
	}
	return p, nil
}

// A reused branch name is insufficient evidence for a closed PR.
func (q *lookup) carries(p pull, commit string) (bool, error) {
	if commit == "" || commit == p.Head.SHA {
		return true, nil
	}
	for page := 1; page <= 3; page++ {
		var rows []struct{ SHA string }
		if err := q.get(p.repo, p.route()+"/commits?per_page=100&page="+strconv.Itoa(page), &rows); err != nil {
			return false, err
		}
		for _, r := range rows {
			if r.SHA == commit {
				return true, nil
			}
		}
		if len(rows) < 100 {
			break
		}
	}
	return false, nil
}

func (q *lookup) pick(git Checkout, bases []string, optional bool) (*Status, bool, error) {
	owner, _, _ := strings.Cut(git.Head, "/")
	label := owner + ":" + git.Branch
	var all []pull
	answered, headAnswered := false, false
	for _, repo := range bases {
		var rows []pull
		err := q.get(repo, "/pulls?head="+url.QueryEscape(label)+"&state=all&sort=updated&direction=desc&per_page=100", &rows)
		if err == notFound {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		answered = true
		if strings.EqualFold(repo, git.Head) {
			headAnswered = true
		}
		for _, p := range rows {
			// GitHub can silently drop a head filter it cannot parse.
			if !strings.EqualFold(p.Head.Label, label) {
				continue
			}
			if p.Number <= 0 {
				return nil, false, unavailable
			}
			p.repo = repo
			all = append(all, p)
		}
	}
	if !answered {
		if optional {
			return nil, false, nil
		}
		return nil, false, notFound
	}
	newest := func(a, b pull) int { return b.Updated.Compare(a.Updated) }
	slices.SortStableFunc(all, newest)
	for i, p := range all {
		if p.State != "open" {
			continue
		}
		// A push or merge may have landed after the list snapshot.
		d, err := q.detail(p.repo, p.Number)
		if err != nil {
			return nil, false, err
		}
		all[i] = d
		if d.State == "open" {
			status, err := q.status(d)
			return status, false, err
		}
	}
	slices.SortStableFunc(all, newest)
	for i, p := range all {
		if i >= 3 && git.SHA != "" && p.Head.SHA != git.SHA {
			continue
		}
		ok, err := q.carries(p, git.SHA)
		if err != nil {
			return nil, false, err
		}
		if ok {
			status, err := q.status(p)
			return status, false, err
		}
	}
	return nil, headAnswered, nil
}

func (q *lookup) find(git Checkout) (*Status, error) {
	if git.Pinned > 0 {
		p, err := q.detail(git.PinnedRepo, git.Pinned)
		if err == nil {
			if p.State == "open" {
				return q.status(p)
			}
			var ok bool
			ok, err = q.carries(p, git.SHA)
			if ok {
				return q.status(p)
			}
		}
		if err != nil && err != notFound {
			return nil, err
		}
	}
	result, parent, err := q.pick(git, git.Bases, false)
	if err != nil || !parent {
		return result, err
	}
	// origin may be a fork with no upstream in the local config.
	var repo struct {
		Parent struct {
			Name string `json:"full_name"`
		}
	}
	if err := q.get(git.Head, "", &repo); err != nil {
		return nil, err
	}
	name := repo.Parent.Name
	if !validRepo(name) || slices.ContainsFunc(git.Bases, func(b string) bool { return strings.EqualFold(name, b) }) {
		return nil, nil
	}
	result, _, err = q.pick(git, []string{name}, true)
	return result, err
}

func link(raw string) string {
	u, err := url.Parse(raw)
	if err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !privacy.Sensitive(raw) {
		return raw
	}
	return ""
}
