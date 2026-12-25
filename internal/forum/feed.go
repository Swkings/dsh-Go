package forum

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type Category struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	CanCreate bool   `json:"canCreate"`
}

type wireCategory struct {
	Category
	Position   int  `json:"position"`
	ParentID   *int `json:"parent_category_id"`
	Restricted bool `json:"read_restricted"`
	Permission *int `json:"permission"`
}

func (c Client) Categories(ctx context.Context) ([]Category, error) {
	var site struct {
		Uncategorized int            `json:"uncategorized_category_id"`
		Categories    []wireCategory `json:"categories"`
	}
	if err := c.get(ctx, "/site.json", nil, &site); err != nil {
		return nil, err
	}
	if site.Categories == nil {
		return nil, errFormat
	}
	slices.SortStableFunc(site.Categories, func(a, b wireCategory) int { return a.Position - b.Position })
	out := []Category{}
	for _, cat := range site.Categories {
		if cat.ParentID == nil && (!cat.Restricted || c.key != "") && cat.ID != site.Uncategorized && validCategory(cat.Category) {
			cat.CanCreate = cat.Permission == nil || *cat.Permission == 1
			out = append(out, cat.Category)
		}
	}
	return out, nil
}

func validCategory(cat Category) bool {
	return cat.ID > 0 && cat.Slug != "" && cat.Slug != "." && cat.Slug != ".." && !strings.ContainsAny(cat.Slug, "/\\")
}

type Query struct {
	Feed     string    `json:"feed"`
	Page     int       `json:"page"`
	Search   string    `json:"search,omitempty"`
	Category *Category `json:"category,omitempty"`
}

type Page struct {
	Topics  []Topic `json:"topics"`
	HasMore bool    `json:"hasMore"`
}

type Topic struct {
	ID          int      `json:"id"`
	Title       string   `json:"title"`
	CategoryID  int      `json:"categoryId"`
	Author      string   `json:"author"`
	ActivityAt  string   `json:"activityAt"`
	Replies     int      `json:"replies"`
	Views       int      `json:"views"`
	Likes       int      `json:"likes"`
	Pinned      bool     `json:"pinned"`
	Closed      bool     `json:"closed"`
	Archived    bool     `json:"archived"`
	Tags        []string `json:"tags"`
	Excerpt     string   `json:"excerpt"`
	MatchID     int      `json:"matchId"`
	MatchNumber int      `json:"matchNumber"`
}

type wireTopic struct {
	ID         int    `json:"id"`
	Title      string `json:"title"`
	Fancy      string `json:"fancy_title"`
	CategoryID int    `json:"category_id"`
	LastPoster string `json:"last_poster_username"`
	Posters    []struct {
		UserID      int    `json:"user_id"`
		Description string `json:"description"`
	} `json:"posters"`
	ActivityAt string            `json:"last_posted_at"`
	BumpedAt   string            `json:"bumped_at"`
	CreatedAt  string            `json:"created_at"`
	Count      int               `json:"posts_count"`
	Views      int               `json:"views"`
	Likes      int               `json:"like_count"`
	Pinned     bool              `json:"pinned"`
	Closed     bool              `json:"closed"`
	Archived   bool              `json:"archived"`
	Tags       []json.RawMessage `json:"tags"`
	Excerpt    string            `json:"excerpt"`
}

func (in wireTopic) topic(users map[int]string) Topic {
	t := Topic{ID: in.ID, Title: html.UnescapeString(in.Title), CategoryID: in.CategoryID, Author: in.LastPoster,
		ActivityAt: in.ActivityAt, Replies: max(0, in.Count-1), Views: in.Views, Likes: in.Likes, Pinned: in.Pinned,
		Closed: in.Closed, Archived: in.Archived, Tags: []string{}, Excerpt: plain(in.Excerpt)}
	if t.Title == "" {
		t.Title = plain(in.Fancy)
	}
	if t.ActivityAt == "" {
		t.ActivityAt = in.BumpedAt
	}
	if t.ActivityAt == "" {
		t.ActivityAt = in.CreatedAt
	}
	for i, p := range in.Posters {
		if name := users[p.UserID]; name != "" && (i == 0 || strings.Contains(p.Description, "Original Poster")) {
			t.Author = name
		}
	}
	for _, raw := range in.Tags {
		var tag struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(raw, &tag) != nil {
			_ = json.Unmarshal(raw, &tag.Name)
		}
		if tag.Name != "" {
			t.Tags = append(t.Tags, tag.Name)
		}
	}
	return t
}

func (c Client) Topics(ctx context.Context, q Query) (Page, error) {
	if q.Page < 0 {
		return Page{}, errInvalid
	}
	params := url.Values{}
	if q.Page > 0 {
		params.Set("page", strconv.Itoa(q.Page))
	}
	var path string
	switch q.Feed {
	case "latest":
		path = "/latest.json"
	case "top":
		path = "/top.json"
		params.Set("period", "monthly")
	case "category":
		if q.Category == nil || !validCategory(*q.Category) {
			return Page{}, errInvalid
		}
		path = fmt.Sprintf("/c/%s/%d/l/latest.json", url.PathEscape(q.Category.Slug), q.Category.ID)
	case "search":
		query := strings.TrimSpace(q.Search)
		if query == "" {
			return Page{}, errInvalid
		}
		params.Set("q", query)
		// The search endpoint alone uses one-based pages.
		if q.Page > 0 {
			params.Set("page", strconv.Itoa(q.Page+1))
		}
		return c.search(ctx, params)
	default:
		return Page{}, errInvalid
	}
	var result struct {
		Users []struct {
			ID       int    `json:"id"`
			Username string `json:"username"`
		} `json:"users"`
		List struct {
			Topics []wireTopic `json:"topics"`
			More   string      `json:"more_topics_url"`
		} `json:"topic_list"`
	}
	if err := c.get(ctx, path, params, &result); err != nil {
		return Page{}, err
	}
	if result.List.Topics == nil {
		return Page{}, errFormat
	}
	users := make(map[int]string)
	for _, u := range result.Users {
		users[u.ID] = u.Username
	}
	page := Page{Topics: []Topic{}}
	for _, raw := range result.List.Topics {
		if raw.ID > 0 {
			page.Topics = append(page.Topics, raw.topic(users))
		}
	}
	page.HasMore = result.List.More != "" && len(page.Topics) > 0
	return page, nil
}

func (c Client) search(ctx context.Context, params url.Values) (Page, error) {
	var result struct {
		Topics []wireTopic `json:"topics"`
		Posts  []struct {
			ID        int    `json:"id"`
			TopicID   int    `json:"topic_id"`
			Number    int    `json:"post_number"`
			Blurb     string `json:"blurb"`
			Username  string `json:"username"`
			CreatedAt string `json:"created_at"`
		} `json:"posts"`
		Grouped struct {
			More      bool `json:"more_full_page_results"`
			MorePosts bool `json:"more_posts"`
		} `json:"grouped_search_result"`
	}
	if err := c.get(ctx, "/search.json", params, &result); err != nil {
		return Page{}, err
	}
	if result.Posts == nil {
		return Page{}, errFormat
	}
	topics := make(map[int]Topic)
	for _, t := range result.Topics {
		if t.ID > 0 {
			topics[t.ID] = t.topic(nil)
		}
	}
	page := Page{Topics: []Topic{}}
	for _, p := range result.Posts {
		if t, ok := topics[p.TopicID]; ok {
			t.MatchID, t.MatchNumber = p.ID, max(1, p.Number)
			t.Author, t.ActivityAt, t.Excerpt = p.Username, p.CreatedAt, plain(p.Blurb)
			page.Topics = append(page.Topics, t)
		}
	}
	page.HasMore = (result.Grouped.More || result.Grouped.MorePosts) && len(page.Topics) > 0
	return page, nil
}
