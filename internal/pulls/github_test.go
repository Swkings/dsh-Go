package pulls

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

type respond func(*http.Request, *httptest.ResponseRecorder)

func (f respond) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	f(req, w)
	return w.Result(), nil
}

var topic = Checkout{Head: "octo/app", Branch: "feat/x", Bases: []string{"octo/app"}}

func sample(n int, state, sha string) map[string]any {
	return map[string]any{"number": n, "title": "Update", "state": state, "head": map[string]any{"ref": "feat/x", "sha": sha, "label": "octo:feat/x"}, "base": map[string]any{"ref": "main"}}
}

func TestGitHubLive(t *testing.T) {
	detail := sample(2, "open", "abc123")
	detail["draft"] = true
	detail["mergeable_state"] = "dirty"
	detail["requested_teams"] = []any{map[string]any{}}
	routes := map[string]any{
		"/pulls":   []any{sample(1, "closed", "abc000"), sample(2, "open", "abc001")},
		"/pulls/2": detail,
		"/commits/abc123/check-runs": map[string]any{"total_count": 105, "check_runs": []any{
			map[string]any{"name": "docs", "status": "completed", "conclusion": "skipped"},
			map[string]any{"name": "lint", "status": "in_progress"},
			map[string]any{"name": "test", "status": "completed", "conclusion": "failure", "details_url": "https://checks.example/run/1"},
			map[string]any{"name": "build", "status": "completed", "conclusion": "success"},
		}},
		"/commits/abc123/status": map[string]any{"statuses": []any{
			map[string]any{"context": "Review", "state": "success", "target_url": "http://example.test"},
			map[string]any{"context": "Run", "state": "failure", "target_url": "https://user:test@example.test"},
		}},
		"/pulls/2/reviews": []any{
			map[string]any{"user": map[string]int{"id": 1}, "state": "APPROVED"},
			map[string]any{"user": map[string]int{"id": 1}, "state": "COMMENTED"},
			map[string]any{"user": map[string]int{"id": 2}, "state": "CHANGES_REQUESTED"},
			map[string]any{"user": map[string]int{"id": 2}, "state": "DISMISSED"},
		},
	}
	var calls, cacheHits int
	api := Client{Transport: respond(func(req *http.Request, w *httptest.ResponseRecorder) {
		calls++
		if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer fixture" {
			t.Fatal("unexpected authorization target")
		}
		path := strings.TrimPrefix(req.URL.Path, "/repos/octo/app")
		response, exists := routes[path]
		if !exists {
			t.Fatal("unexpected endpoint", path)
		}
		if path == "/pulls" && (req.URL.Query().Get("head") != "octo:feat/x" || req.URL.Query().Get("state") != "all") {
			t.Fatal("incorrect head filter")
		}
		if req.Header.Get("If-None-Match") == "fixture" {
			cacheHits++
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", "fixture")
		json.NewEncoder(w).Encode(response)
	})}
	for range 2 {
		result := api.Find(t.Context(), topic, "fixture")
		p := result.Pull
		if p == nil || p.State != "draft" || p.Merge != "conflicts" || p.Review != "approved" || !p.Truncated {
			t.Fatal("incorrect live status", result.Failure)
		}
		var names []string
		for _, check := range p.Checks {
			names = append(names, check.Name)
			if (check.URL != "") != (check.Name == "test") {
				t.Fatal("invalid check link")
			}
		}
		if !slices.Equal(names, []string{"Run", "test", "lint", "Review", "build", "docs"}) {
			t.Fatal("unexpected check order", names)
		}
	}
	if calls != 10 || cacheHits != 5 {
		t.Fatal("response cache was not revalidated")
	}
}

func TestGitHubReusedBranchAndFork(t *testing.T) {
	git := topic
	git.SHA = "abc"
	git.PinnedRepo = "upstream/app"
	git.Pinned = 3
	calls := 0
	api := Client{Transport: respond(func(req *http.Request, w *httptest.ResponseRecorder) {
		calls++
		if req.Header.Get("Authorization") != "" {
			t.Fatal("unexpected credentials")
		}
		var response any
		switch req.URL.Path {
		case "/repos/upstream/app/pulls/3":
			w.WriteHeader(404)
			return
		case "/repos/octo/app/pulls":
			foreign := sample(90, "open", "abc")
			foreign["head"] = map[string]string{"label": "other:feat/x"}
			response = []any{foreign, sample(7, "open", "aaa")}
		case "/repos/octo/app/pulls/7":
			response = sample(7, "closed", "bbb")
		case "/repos/octo/app/pulls/7/commits":
			response = []any{}
		case "/repos/octo/app":
			response = map[string]any{"parent": map[string]string{"full_name": "parent/app"}}
		case "/repos/parent/app/pulls":
			p := sample(42, "closed", "aaa")
			p["merged_at"] = "2025-01-05"
			response = []any{p}
		case "/repos/parent/app/pulls/42/commits":
			if req.URL.Query().Get("page") == "1" {
				response = make([]struct{}, 100)
			} else {
				response = []any{map[string]string{"sha": "abc"}}
			}
		default:
			t.Fatal("unexpected endpoint")
		}
		json.NewEncoder(w).Encode(response)
	})}
	result := api.Find(t.Context(), git, "")
	if result.Pull == nil || result.Pull.State != "merged" || result.Pull.Repo != "parent/app" || result.Pull.Number != 42 || calls != 8 {
		t.Fatal("missed fork parent", result.Failure)
	}
}

func TestGitHubErrorsAndRedirects(t *testing.T) {
	for _, tc := range []struct {
		code     int
		location string
		want     error
	}{
		{401, "", Unauthorized}, {404, "", notFound}, {403, "", limited}, {429, "", limited}, {503, "", unavailable},
		{301, "https://api.github.com/new", notFound},
		{301, "https://api.github.com.invalid/new", unavailable},
		{302, "https://other.example", unavailable},
		{307, "http://api.github.com/new", unavailable},
		{308, "https://user@api.github.com/new", unavailable},
	} {
		t.Run(strconv.Itoa(tc.code), func(t *testing.T) {
			calls := 0
			api := Client{Transport: respond(func(req *http.Request, w *httptest.ResponseRecorder) {
				calls++
				if req.URL.Host != "api.github.com" || req.URL.User != nil || req.URL.Scheme != "https" {
					t.Fatal("unsafe redirect")
				}
				if calls > 1 {
					w.WriteHeader(404)
					return
				}
				if tc.location != "" {
					w.Header().Set("Location", tc.location)
				}
				if tc.code == 429 {
					w.Header().Set("Retry-After", "60")
				}
				w.WriteHeader(tc.code)
				w.WriteString("secondary rate limit")
			})}
			result := api.Find(t.Context(), topic, "fixture")
			if result.Failure != tc.want.Error() || (tc.want == limited && result.RetryAt <= time.Now().UnixMilli()) {
				t.Fatal("incorrect failure", result.Failure)
			}
		})
	}
}
