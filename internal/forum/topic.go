package forum

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
)

type Detail struct {
	Topic     Topic  `json:"topic"`
	Stream    []int  `json:"stream"`
	Posts     []Post `json:"posts"`
	ChunkSize int    `json:"chunkSize"`
	CanReply  bool   `json:"canReply"`
}

type Post struct {
	ID        int    `json:"id"`
	Number    int    `json:"number"`
	Author    string `json:"author"`
	CreatedAt string `json:"createdAt"`
	ReplyTo   int    `json:"replyTo"`
	Likes     int    `json:"likes"`
	Liked     bool   `json:"liked"`
	CanLike   bool   `json:"canLike"`
	CanUnlike bool   `json:"canUnlike"`
	Hidden    bool   `json:"hidden"`
	Parts     []Part `json:"parts"`
}

type wirePost struct {
	ID        int    `json:"id"`
	TopicID   int    `json:"topic_id"`
	Number    int    `json:"post_number"`
	Username  string `json:"username"`
	CreatedAt string `json:"created_at"`
	ReplyTo   int    `json:"reply_to_post_number"`
	Likes     int    `json:"like_count"`
	Reaction  bool   `json:"current_user_used_main_reaction"`
	Actions   []struct {
		ID      int  `json:"id"`
		Count   int  `json:"count"`
		Acted   bool `json:"acted"`
		CanAct  bool `json:"can_act"`
		CanUndo bool `json:"can_undo"`
	} `json:"actions_summary"`
	Hidden      bool    `json:"hidden"`
	DeletedAt   *string `json:"deleted_at"`
	UserDeleted bool    `json:"user_deleted"`
	Cooked      string  `json:"cooked"`
}

func (w wirePost) post() Post {
	p := Post{ID: w.ID, Number: w.Number, CreatedAt: w.CreatedAt, Parts: []Part{}}
	if w.Hidden || w.DeletedAt != nil || w.UserDeleted {
		p.Hidden = true
		return p
	}
	p.Author, p.ReplyTo, p.Likes = w.Username, w.ReplyTo, w.Likes
	p.Liked = w.Reaction
	for _, a := range w.Actions {
		if a.ID == 2 {
			p.Liked, p.CanLike, p.CanUnlike = p.Liked || a.Acted, a.CanAct, a.CanUndo
			if a.Count > 0 {
				p.Likes = a.Count
			}
		}
	}
	p.Parts = parse(w.Cooked)
	return p
}

type wireStream struct {
	Stream []int      `json:"stream"`
	Posts  []wirePost `json:"posts"`
}

func (c Client) Topic(ctx context.Context, id int) (Detail, error) {
	return c.topic(ctx, id, fmt.Sprintf("/t/%d.json", id))
}

// TopicAt addresses a post number, not a post ID. Its returned chunk may
// start in the middle of the stream. Preserve the complete ID order.
func (c Client) TopicAt(ctx context.Context, id, postNumber int) (Detail, error) {
	if postNumber <= 0 {
		return Detail{}, errInvalid
	}
	return c.topic(ctx, id, fmt.Sprintf("/t/%d/%d.json", id, postNumber))
}

func (c Client) topic(ctx context.Context, id int, path string) (Detail, error) {
	if id <= 0 {
		return Detail{}, errInvalid
	}
	var result struct {
		wireTopic
		Stream    wireStream `json:"post_stream"`
		ChunkSize int        `json:"chunk_size"`
		Details   struct {
			CanCreatePost bool `json:"can_create_post"`
		} `json:"details"`
	}
	if err := c.get(ctx, path, nil, &result); err != nil {
		return Detail{}, err
	}
	if result.ID != id || result.Stream.Posts == nil {
		return Detail{}, errFormat
	}
	d := Detail{Topic: result.topic(nil), Stream: result.Stream.Stream, Posts: []Post{}, ChunkSize: result.ChunkSize}
	d.CanReply = result.Details.CanCreatePost
	if d.ChunkSize <= 0 {
		d.ChunkSize = 20
	}
	for _, p := range result.Stream.Posts {
		if p.ID > 0 && (p.TopicID == id || p.TopicID == 0) {
			d.Posts = append(d.Posts, p.post())
		}
	}
	if len(d.Posts) > 0 && d.Posts[0].Number == 1 {
		d.Topic.Author = d.Posts[0].Author
	}
	return d, nil
}

func (c Client) Posts(ctx context.Context, id int, postIDs []int) ([]Post, error) {
	if id <= 0 {
		return nil, errInvalid
	}
	if len(postIDs) == 0 {
		return []Post{}, nil
	}
	params := url.Values{}
	for _, postID := range postIDs {
		if postID <= 0 {
			return nil, errInvalid
		}
		params.Add("post_ids[]", strconv.Itoa(postID))
	}
	var result struct {
		ID     int        `json:"id"`
		Stream wireStream `json:"post_stream"`
	}
	if err := c.get(ctx, fmt.Sprintf("/t/%d/posts.json", id), params, &result); err != nil {
		return nil, err
	}
	if (result.ID != 0 && result.ID != id) || result.Stream.Posts == nil {
		return nil, errFormat
	}
	byID := make(map[int]wirePost)
	for _, p := range result.Stream.Posts {
		if p.TopicID == id || p.TopicID == 0 {
			byID[p.ID] = p
		}
	}
	// Posts removed since the initial snapshot may be absent from the page.
	out := []Post{}
	for _, postID := range postIDs {
		if p, ok := byID[postID]; ok {
			out = append(out, p.post())
			delete(byID, postID)
		}
	}
	return out, nil
}
