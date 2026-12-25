package forum

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strconv"
)

type Notification struct {
	ID           int    `json:"id"`
	Type         int    `json:"type"`
	Read         bool   `json:"read"`
	HighPriority bool   `json:"highPriority"`
	CreatedAt    string `json:"createdAt"`
	TopicID      int    `json:"topicId"`
	PostNumber   int    `json:"postNumber"`
	Title        string `json:"title"`
	Actor        string `json:"actor"`
	BadgeName    string `json:"badgeName"`
	Count        int    `json:"count"`
}

type NotificationPage struct {
	Items   []Notification `json:"items"`
	Total   int            `json:"total"`
	HasMore bool           `json:"hasMore"`
}

type wireNotification struct {
	ID           int    `json:"id"`
	Type         int    `json:"notification_type"`
	Read         bool   `json:"read"`
	HighPriority bool   `json:"high_priority"`
	CreatedAt    string `json:"created_at"`
	TopicID      int    `json:"topic_id"`
	PostNumber   int    `json:"post_number"`
	Title        string `json:"fancy_title"`
	Data         struct {
		Title     string `json:"topic_title"`
		Display   string `json:"display_username"`
		Original  string `json:"original_username"`
		Username  string `json:"username"`
		BadgeName string `json:"badge_name"`
		Count     int    `json:"count"`
	} `json:"data"`
}

func (a *Account) Notifications(ctx context.Context, offset int) (NotificationPage, error) {
	if offset < 0 {
		return NotificationPage{}, errInvalid
	}
	c, err := a.session(0)
	if err != nil {
		return NotificationPage{}, err
	}
	params := url.Values{"limit": {"30"}}
	if offset > 0 {
		params.Set("offset", strconv.Itoa(offset))
	}
	var result struct {
		Items []wireNotification `json:"notifications"`
		Total *int               `json:"total_rows_notifications"`
		More  string             `json:"load_more_notifications"`
	}
	if err = c.get(ctx, "/notifications.json", params, &result); err != nil {
		return NotificationPage{}, err
	}
	if result.Items == nil {
		return NotificationPage{}, errFormat
	}
	page := NotificationPage{Items: []Notification{}, Total: len(result.Items), HasMore: result.More != "" && len(result.Items) > 0}
	if result.Total != nil {
		page.Total = *result.Total
	}
	for _, n := range result.Items {
		if n.ID <= 0 {
			return NotificationPage{}, errFormat
		}
		page.Items = append(page.Items, Notification{
			ID: n.ID, Type: n.Type, Read: n.Read, HighPriority: n.HighPriority, CreatedAt: n.CreatedAt,
			TopicID: n.TopicID, PostNumber: n.PostNumber, Title: plain(cmp.Or(n.Title, n.Data.Title)),
			Actor: cmp.Or(n.Data.Display, n.Data.Original, n.Data.Username), BadgeName: n.Data.BadgeName, Count: cmp.Or(n.Data.Count, 1),
		})
	}
	return page, nil
}

func (a *Account) MarkRead(ctx context.Context, owner, id int) error {
	if id < 0 {
		return errInvalid
	}
	c, err := a.writer(owner)
	if err != nil {
		return err
	}
	form := url.Values{}
	if id > 0 {
		form.Set("id", strconv.Itoa(id))
	}
	return c.send(ctx, http.MethodPut, "/notifications/mark-read.json", nil, form, nil)
}
