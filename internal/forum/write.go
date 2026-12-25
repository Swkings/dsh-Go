package forum

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type Draft struct {
	Owner      int    `json:"owner"`
	Title      string `json:"title"`
	Raw        string `json:"raw"`
	CategoryID int    `json:"categoryId"`
	TopicID    int    `json:"topicId"`
	ReplyTo    int    `json:"replyTo"`
}

type Published struct {
	Queued  bool  `json:"queued"`
	TopicID int   `json:"topicId"`
	Post    *Post `json:"post,omitempty"`
}

func (a *Account) Publish(ctx context.Context, draft Draft) (Published, error) {
	if strings.TrimSpace(draft.Raw) == "" || draft.TopicID < 0 || draft.CategoryID < 0 || draft.ReplyTo < 0 {
		return Published{}, errInvalid
	}
	form := url.Values{"raw": {draft.Raw}}
	if draft.TopicID == 0 {
		if strings.TrimSpace(draft.Title) == "" || draft.ReplyTo != 0 {
			return Published{}, errInvalid
		}
		form.Set("title", draft.Title)
		form.Set("archetype", "regular")
		if draft.CategoryID > 0 {
			form.Set("category", strconv.Itoa(draft.CategoryID))
		}
	} else {
		form.Set("topic_id", strconv.Itoa(draft.TopicID))
		if draft.ReplyTo > 0 {
			form.Set("reply_to_post_number", strconv.Itoa(draft.ReplyTo))
		}
	}
	c, err := a.writer(draft.Owner)
	if err != nil {
		return Published{}, err
	}
	var result struct {
		wirePost
		Action string    `json:"action"`
		Post   *wirePost `json:"post"`
	}
	if err = c.send(ctx, http.MethodPost, "/posts.json", nil, form, &result); err != nil {
		return Published{}, err
	}
	if result.Action == "enqueued" {
		return Published{Queued: true}, nil
	}
	p := result.wirePost
	if result.Post != nil {
		p = *result.Post
	}
	if p.ID <= 0 || p.TopicID <= 0 || (draft.TopicID > 0 && draft.TopicID != p.TopicID) {
		return Published{}, errFormat
	}
	post := p.post()
	return Published{TopicID: p.TopicID, Post: &post}, nil
}

func (a *Account) Like(ctx context.Context, owner, postID int, liked bool) error {
	if postID <= 0 {
		return errInvalid
	}
	c, err := a.writer(owner)
	if err != nil {
		return err
	}
	fields := url.Values{"post_action_type_id": {"2"}}
	if !liked {
		return c.send(ctx, http.MethodDelete, fmt.Sprintf("/post_actions/%d.json", postID), fields, nil, nil)
	}
	fields.Set("id", strconv.Itoa(postID))
	fields.Set("flag_topic", "false")
	return c.send(ctx, http.MethodPost, "/post_actions.json", nil, fields, nil)
}
