package desktop

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type communityTransport func(*http.Request) (*http.Response, error)

func (f communityTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCommunitySource(t *testing.T) {
	const payload = `{"schema":1,"revision":2}`
	requests := 0
	fake := communityTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.Method != http.MethodGet || r.URL.Scheme != "https" || !strings.HasSuffix(r.URL.Path, "/community.json") ||
			r.Header.Get("Accept") != "application/json" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatal("invalid public feed request")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	for _, name := range []string{"github", "jsdelivr", "fastly"} {
		got, err := readCommunityFeed(t.Context(), name, fake)
		if err != nil || got != payload {
			t.Fatalf("source %s: %v", name, err)
		}
	}
	if _, err := readCommunityFeed(t.Context(), "https://example.net/feed", fake); err == nil || err.Error() != "community/source" || requests != 3 {
		t.Fatal("unexpected request outside the bundled source set")
	}
}

func TestCommunityFeedLimits(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{302, "", "community/network"},
		{404, "", "community/network"},
		{200, "\xff", "community/invalid-feed"},
		{200, strings.Repeat("x", 256*1024+1), "community/invalid-feed"},
	} {
		calls := 0
		fake := communityTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)),
				Header: http.Header{"Location": {"https://example.net/feed"}}}, nil
		})
		if _, err := readCommunityFeed(t.Context(), "github", fake); err == nil || err.Error() != tc.want || calls != 1 {
			t.Fatalf("want one request, error %s; got %d requests, error %v", tc.want, calls, err)
		}
	}
}

func TestCommunityLink(t *testing.T) {
	const address = "https://example.org/community?a=1#more"
	if actual, err := communityLink(address); err != nil || actual != address {
		t.Fatal("valid HTTPS link rejected")
	}
	for _, raw := range []string{"http://example.org", "javascript:alert(1)", "https:///path", "https://user@example.org", "file:///tmp/example", "dshgo://pair", "https://example.org/\n"} {
		if _, err := communityLink(raw); err == nil || err.Error() != "community/invalid-link" {
			t.Fatal("unsafe community link enabled")
		}
	}
}
