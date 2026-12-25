package forum

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

func TestForumMutations(t *testing.T) {
	ctx := t.Context()
	const posted = `{"id":9,"topic_id":5,"post_number":2,"cooked":"<p>你好</p>"}`
	raw := "你好 & +\n正文"
	type request struct {
		method, path string
		form         url.Values
		result       string
	}
	requests := []request{
		{"POST", "/posts.json", url.Values{"title": {"标题"}, "raw": {raw}, "category": {"2"}, "archetype": {"regular"}}, `{"post":` + posted + `}`},
		{"POST", "/posts.json", url.Values{"topic_id": {"5"}, "raw": {raw}, "reply_to_post_number": {"1"}}, posted},
		{"POST", "/posts.json", url.Values{"topic_id": {"5"}, "raw": {raw}}, `{"action":"enqueued"}`},
		{"POST", "/post_actions.json", url.Values{"id": {"9"}, "post_action_type_id": {"2"}, "flag_topic": {"false"}}, `{"success":"OK"}`},
		{"DELETE", "/post_actions/9.json?post_action_type_id=2", nil, `{"success":true}`},
		{"PUT", "/notifications/mark-read.json", url.Values{"id": {"7"}}, ""},
		{"PUT", "/notifications/mark-read.json", url.Values{}, `{"success":"OK"}`},
	}
	a := accountWith(t, transportFunc(func(r *http.Request) (*http.Response, error) {
		if len(requests) == 0 {
			t.Fatal("unexpected extra write")
		}
		want := requests[0]
		requests = requests[1:]
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Method != want.method || r.URL.String() != origin+want.path || string(body) != want.form.Encode() {
			t.Fatalf("invalid request for %s %s", want.method, want.path)
		}
		if r.Header.Get("User-Api-Key") != "fixture" || r.Header.Get("User-Api-Client-Id") != "install" ||
			(want.form != nil && r.Header.Get("Content-Type") != "application/x-www-form-urlencoded") {
			t.Fatal("missing authenticated form headers")
		}
		return response(200, want.result).transport.RoundTrip(r)
	}))
	for _, draft := range []Draft{{Owner: 3, Title: "标题", CategoryID: 2, Raw: raw}, {Owner: 3, TopicID: 5, ReplyTo: 1, Raw: raw}} {
		p, err := a.Publish(ctx, draft)
		if err != nil || p.Queued || p.TopicID != 5 || p.Post == nil || p.Post.Number != 2 || p.Post.ID != 9 || len(p.Post.Parts) != 2 {
			t.Fatal("publication receipt missing", err)
		}
	}
	p, err := a.Publish(ctx, Draft{Owner: 3, TopicID: 5, Raw: raw})
	if err != nil || !p.Queued || p.Post != nil || p.TopicID != 0 {
		t.Fatal("moderation queue reported as published")
	}
	for _, err := range []error{a.Like(ctx, 3, 9, true), a.Like(ctx, 3, 9, false), a.MarkRead(ctx, 3, 7), a.MarkRead(ctx, 3, 0)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(requests) != 0 {
		t.Fatal("omitted write")
	}
}

func TestNoCrossAccountWrite(t *testing.T) {
	ctx := t.Context()
	a := accountWith(t, transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid or stale request sent")
		return nil, nil
	}))
	for _, owner := range []int{0, 4} {
		_, err := a.Publish(ctx, Draft{Owner: owner, Title: "title", Raw: "draft"})
		for _, e := range []error{err, a.Like(ctx, owner, 9, true), a.MarkRead(ctx, owner, 0), a.SignOut(ctx, owner)} {
			if !errors.Is(e, errChanged) {
				t.Fatal("owner check failed", e)
			}
		}
	}
	for _, draft := range []Draft{{Owner: 3, Title: "title"}, {Owner: 3, Raw: "reply"}, {Owner: 3, Raw: "reply", TopicID: -2}, {Owner: 3, Title: "title", Raw: "draft", ReplyTo: 3}} {
		if _, err := a.Publish(ctx, draft); !errors.Is(err, errInvalid) {
			t.Fatal("invalid draft accepted")
		}
	}
	_, err := a.Notifications(ctx, -1)
	_, badPost := a.Client().TopicAt(ctx, 1, 0)
	for _, e := range []error{err, badPost, a.Like(ctx, 3, 0, true), a.MarkRead(ctx, 3, -1)} {
		if !errors.Is(e, errInvalid) {
			t.Fatal("invalid input accepted")
		}
	}
	a.store.(*memoryStore).writeErr = errors.New("private storage detail")
	if err := a.SignOut(ctx, 3); !errors.Is(err, errStorage) {
		t.Fatal("reported sign-out after failed local write")
	}
}

func TestServerRefusalAndRedirection(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{422, `{"errors":["private content"]}`, errRejected},
		{200, `{"success":false}`, errRejected},
		{200, `{"errors":["private content"]}`, errRejected},
		{200, `{"id":2,"topic_id":10}`, errFormat},
		{200, `{"success":"OK"}`, errFormat},
		{403, "private content", errForbidden},
		{307, "", errUnavailable},
	} {
		calls := 0
		a := accountWith(t, transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls > 1 {
				t.Fatal("write retried or redirected")
			}
			resp, err := response(tc.status, tc.body).transport.RoundTrip(r)
			resp.Header = http.Header{"Location": {"https://other.invalid/"}}
			return resp, err
		}))
		if _, err := a.Publish(t.Context(), Draft{Owner: 3, TopicID: 5, Raw: "draft"}); !errors.Is(err, tc.want) {
			t.Fatalf("wrong error mapping for status %d", tc.status)
		}
	}
}

func TestNotificationsAndAnchoredPost(t *testing.T) {
	ctx := t.Context()
	a := accountWith(t, transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.Header.Get("User-Api-Key") != "fixture" {
			t.Fatal("expected authenticated GET")
		}
		var body string
		switch r.URL.RequestURI() {
		case "/session/current.json":
			body = `{"id":3,"username":"demo","unread_notifications":2,"unread_high_priority_notifications":1}`
		case "/site.json":
			body = `{"categories":[{"id":1,"slug":"test","read_restricted":true,"permission":2},{"id":2,"slug":"new"}]}`
		case "/notifications.json?limit=30&offset=30":
			body = `{"notifications":[{"id":7,"notification_type":2,"fancy_title":"A &amp; <b>B</b>","topic_id":5,"post_number":3,"data":{"display_username":"display","original_username":"alt"}},{"id":6,"notification_type":5,"read":true,"data":{"username":"user","topic_title":"caption","count":4}}],"total_rows_notifications":35,"load_more_notifications":"/notifications?offset=60"}`
		case "/notifications.json?limit=30":
			body = `{"notifications":[],"load_more_notifications":"/notifications?offset=30"}`
		case "/t/5/3.json":
			body = `{"id":5,"details":{"can_create_post":true},"post_stream":{"stream":[2,88,42,7],"posts":[{"id":42,"topic_id":5,"post_number":3,"actions_summary":[{"id":2,"count":2,"acted":true,"can_undo":true}]},{"id":7,"topic_id":5,"post_number":4,"actions_summary":[{"id":2,"can_act":true}]}]}}`
		default:
			t.Fatal("unexpected request")
		}
		return response(200, body).transport.RoundTrip(r)
	}))
	st, err := a.Status(ctx)
	if err != nil || st.User == nil || st.User.Unread != 3 || !st.User.CanCreateTopic {
		t.Fatal("unwrapped user response")
	}
	cats, err := a.Client().Categories(ctx)
	if err != nil || len(cats) != 2 || cats[0].CanCreate || !cats[1].CanCreate {
		t.Fatal("category permission lost")
	}
	page, err := a.Notifications(ctx, 0)
	if err != nil || page.HasMore || len(page.Items) != 0 {
		t.Fatal("empty page should stop pagination")
	}
	page, err = a.Notifications(ctx, 30)
	if err != nil || !page.HasMore || page.Total != 35 || len(page.Items) != 2 {
		t.Fatal("notification pagination")
	}
	n := page.Items[0]
	if n.ID != 7 || n.Type != 2 || n.Read || n.Actor != "display" || n.Title != "A & B" || n.Count != 1 || page.Items[1].Count != 4 || !page.Items[1].Read || page.Items[1].Title != "caption" {
		t.Fatal("notification metadata lost")
	}
	d, err := a.Client().TopicAt(ctx, n.TopicID, n.PostNumber)
	if err != nil || !d.CanReply || !slices.Equal(d.Stream, []int{2, 88, 42, 7}) || len(d.Posts) != 2 {
		t.Fatal("anchored stream lost")
	}
	p := d.Posts[0]
	if p.ID != 42 || p.Number != 3 || p.Likes != 2 || !p.Liked || !p.CanUnlike || p.CanLike || !d.Posts[1].CanLike {
		t.Fatal("wrong post or action permissions")
	}
}
