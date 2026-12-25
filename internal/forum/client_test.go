package forum

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fixture(t *testing.T, path string, params url.Values, file string) Client {
	t.Helper()
	return Client{transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		t.Helper()
		if r.Method != "GET" || r.URL.Scheme+"://"+r.URL.Host != origin || r.URL.Path != path || r.URL.RawQuery != params.Encode() {
			t.Fatalf("unexpected request %s %v", r.Method, r.URL)
		}
		if r.Header.Get("Accept") != "application/json" || len(r.Header) != 1 {
			t.Fatal("expected the anonymous Accept header only")
		}
		f, err := os.Open("../../app/test/forum/fixtures/meta_" + file + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Body: f}, nil
	})}
}

func response(status int, body string) Client {
	return Client{transport: transportFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func TestForumFeeds(t *testing.T) {
	ctx := t.Context()
	cats, err := fixture(t, "/site.json", nil, "site").Categories(ctx)
	if err != nil || len(cats) < 2 || cats[0].ID != 207 || cats[1].ID != 65 {
		t.Fatalf("categories %v %v", cats, err)
	}
	for _, tc := range []struct {
		q      Query
		path   string
		params url.Values
	}{
		{Query{Feed: "latest"}, "/latest.json", nil},
		{Query{Feed: "top", Page: 1}, "/top.json", url.Values{"period": {"monthly"}, "page": {"1"}}},
		{Query{Feed: "category", Category: &cats[0]}, "/c/news-and-events/207/l/latest.json", nil},
	} {
		p, err := fixture(t, tc.path, tc.params, "latest").Topics(ctx, tc.q)
		if err != nil || !p.HasMore || len(p.Topics) != 30 {
			t.Fatalf("%s topics %d: %v", tc.path, len(p.Topics), err)
		}
		topic := p.Topics[0]
		if topic.ID != 1 || topic.Title != "Magna velit Consectetur? Aliqua amet!" || !topic.Pinned || topic.CategoryID != 67 || topic.Author != "Discourse" || topic.Likes != 447 || topic.Replies != 0 {
			t.Fatalf("unexpected topic %#v", topic)
		}
	}
	client := response(200, `{"categories":[{"id":1,"slug":"plain"},{"id":2,"slug":"child","parent_category_id":1},{"id":3,"slug":"private","read_restricted":true},{"id":4,"slug":"default"}],"uncategorized_category_id":4}`)
	cats, err = client.Categories(ctx)
	if err != nil || len(cats) != 1 || cats[0].ID != 1 {
		t.Fatalf("nonpublic or nested categories returned %v", cats)
	}
}

func TestForumSearch(t *testing.T) {
	params := url.Values{"q": {"新手 & tags:go"}}
	for page := 0; page <= 1; page++ {
		if page > 0 {
			params.Set("page", "2")
		}
		p, err := fixture(t, "/search.json", params, "search").Topics(t.Context(), Query{Feed: "search", Search: " 新手 & tags:go ", Page: page})
		if err != nil || len(p.Topics) != 12 || !p.HasMore {
			t.Fatalf("search count %d: %v", len(p.Topics), err)
		}
		hit := p.Topics[0]
		if hit.ID != 170079 || hit.MatchID != 846727 || hit.MatchNumber != 1 || hit.Author != "user61" || hit.Title == "" || hit.Excerpt == "" || strings.Contains(hit.Excerpt, "<") {
			t.Fatalf("unexpected search result %#v", hit)
		}
	}
}

func TestForumStream(t *testing.T) {
	ctx := t.Context()
	d, err := fixture(t, "/t/322376.json", nil, "topic_322376").Topic(ctx, 322376)
	if err != nil || len(d.Posts) != 20 || d.ChunkSize != 20 || len(d.Stream) != 142 || d.Topic.ID != 322376 {
		t.Fatalf("topic %d posts %d stream %d: %v", d.Topic.ID, len(d.Posts), len(d.Stream), err)
	}
	ids := d.Stream[20:40]
	params := url.Values{}
	for _, id := range ids {
		params.Add("post_ids[]", strconv.Itoa(id))
	}
	posts, err := fixture(t, "/t/322376/posts.json", params, "posts_322376").Posts(ctx, 322376, ids)
	if err != nil || len(posts) != 20 || posts[0].Number != 26 || posts[0].ID != 1598031 || posts[19].ID != ids[19] {
		t.Fatalf("next chunk %d: %v", len(posts), err)
	}
	c := response(200, `{"post_stream":{"posts":[{"id":2,"topic_id":1},{"id":5,"topic_id":1},{"id":1,"topic_id":1},{"id":4,"topic_id":2}]}}`)
	posts, err = c.Posts(ctx, 1, []int{1, 2, 2, 3, 4})
	if err != nil || len(posts) != 2 || posts[0].ID != 1 || posts[1].ID != 2 {
		t.Fatalf("deleted or unrelated posts %v %v", posts, err)
	}
}

func TestForumCooked(t *testing.T) {
	d, err := fixture(t, "/t/414890.json", nil, "topic_414890").Topic(t.Context(), 414890)
	if err != nil || len(d.Posts) != 10 {
		t.Fatalf("posts %d: %v", len(d.Posts), err)
	}
	has := func(p Post, kind string) bool {
		return slices.ContainsFunc(p.Parts, func(part Part) bool { return part.Kind == kind })
	}
	if d.Posts[0].Likes != 18 || d.Posts[0].Author != "user09" || !has(d.Posts[0], "image") || !has(d.Posts[0], "table") || !has(d.Posts[4], "blockquote") {
		t.Fatal("formatting, author or likes lost")
	}
	markup := `<p>1 &amp; 2 <a href="https://bad.invalid/">link</a><img src="https://bad.invalid/" onerror="unsafe()" alt="sample"></p><pre><code>if x &lt; y</code></pre><iframe>unsafe</iframe><script>unsafe</script><style>unsafe</style><svg>unsafe</svg>`
	got := parse(markup)
	want := []Part{{Kind: "p"}, {Kind: "text", Text: "1 & 2 ", Depth: 1}, {Kind: "text", Text: "link", Depth: 1}, {Kind: "image", Text: "sample", Depth: 1}, {Kind: "pre"}, {Kind: "code", Depth: 1}, {Kind: "text", Text: "if x < y", Depth: 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unsafe/inaccurate content %#v", got)
	}
	if plain(markup) != "1 & 2 link if x < y" {
		t.Fatal("unsafe excerpt")
	}
	for _, p := range []wirePost{{Hidden: true}, {UserDeleted: true}, {DeletedAt: new(string)}} {
		p.Cooked, p.Username = "private content", "private name"
		b, _ := json.Marshal(p.post())
		if strings.Contains(string(b), "private") || !p.post().Hidden {
			t.Fatal("hidden post leaked")
		}
	}
}

func TestForumErrors(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{401, "untrusted", "forum/forbidden"}, {410, "untrusted", "forum/not-found"}, {429, "untrusted", "forum/rate-limited"},
		{500, "untrusted", "forum/unavailable"}, {200, "not JSON", "forum/format"}, {200, "{}", "forum/format"}, {200, `{"errors":["untrusted"]}`, "forum/invalid"},
	} {
		_, err := response(tc.status, tc.body).Topics(ctx, Query{Feed: "latest"})
		if err == nil || err.Error() != tc.want {
			t.Fatalf("%d: %v", tc.status, err)
		}
	}
	c := Client{transport: transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid input sent")
		return nil, nil
	})}
	for _, q := range []Query{{Feed: "search", Search: "  "}, {Feed: "latest", Page: -1}, {Feed: "category", Category: &Category{ID: 1, Slug: "../x"}}, {Feed: "abc"}} {
		if _, err := c.Topics(ctx, q); !errors.Is(err, errInvalid) {
			t.Fatalf("query %#v: %v", q, err)
		}
	}
	if _, err := c.Posts(ctx, 1, []int{2, 0}); !errors.Is(err, errInvalid) {
		t.Fatal(err)
	}
	if _, err := c.Topic(ctx, -1); !errors.Is(err, errInvalid) {
		t.Fatal(err)
	}
	calls := 0
	c.transport = transportFunc(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://bad.invalid/"}}, Body: http.NoBody}, nil
	})
	if _, err := c.Topics(ctx, Query{Feed: "search", Search: "private search"}); !errors.Is(err, errUnavailable) || calls != 1 {
		t.Fatal("followed a redirect")
	}
	c.transport = transportFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("private search") })
	if _, err := c.Topics(ctx, Query{Feed: "search", Search: "private search"}); !errors.Is(err, errUnavailable) {
		t.Fatal("network error leaked")
	}
	if _, err := c.Topics(cancelled(ctx), Query{Feed: "latest"}); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost")
	}
}

func cancelled(parent context.Context) context.Context {
	ctx, cancel := context.WithCancel(parent)
	cancel()
	return ctx
}
