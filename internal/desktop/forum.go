package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/forum"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The browser receives the public authorization request. Only the native
// process reads the encrypted response, and only after a user gesture.
func (s *Service) ForumAccount(ctx context.Context, action string, owner int) (forum.Status, error) {
	var empty forum.Status
	switch action {
	case "status":
	case "begin":
		login, err := s.forum.Begin()
		if err != nil {
			return empty, err
		}
		if mobilePlatform {
			application.Mobile.OpenURL(login)
		} else if err := application.Get().Browser.OpenURL(login); err != nil {
			if err := s.forum.Cancel(); err != nil {
				return empty, err
			}
			return empty, errors.New("forum/browser")
		}
	case "cancel":
		if err := s.forum.Cancel(); err != nil {
			return empty, err
		}
	case "complete":
		text, ok := application.Get().Clipboard.Text()
		if !ok || text == "" {
			return empty, errors.New("forum/clipboard")
		}
		if err := s.forum.Complete(text); err != nil {
			return empty, err
		}
	case "signOut":
		if err := s.forum.SignOut(ctx, owner); err != nil {
			return empty, err
		}
	default:
		return empty, errors.New("forum/invalid")
	}
	return s.forum.Status(ctx)
}

func (s *Service) ForumPublish(ctx context.Context, draft forum.Draft, confirmed bool) (forum.Published, error) {
	if !confirmed {
		return forum.Published{}, errors.New("forum/confirmation")
	}
	return s.forum.Publish(ctx, draft)
}

func (s *Service) ForumLike(ctx context.Context, owner, postID int, liked bool) error {
	return s.forum.Like(ctx, owner, postID, liked)
}

func (s *Service) ForumNotifications(ctx context.Context, offset int) (forum.NotificationPage, error) {
	return s.forum.Notifications(ctx, offset)
}

func (s *Service) ForumMarkRead(ctx context.Context, owner, id int) error {
	return s.forum.MarkRead(ctx, owner, id)
}

func (s *Service) ForumCategories(ctx context.Context) ([]forum.Category, error) {
	return s.forum.Client().Categories(ctx)
}

func (s *Service) ForumTopics(ctx context.Context, query forum.Query) (forum.Page, error) {
	return s.forum.Client().Topics(ctx, query)
}

func (s *Service) ForumTopic(ctx context.Context, id int) (forum.Detail, error) {
	return s.forum.Client().Topic(ctx, id)
}

func (s *Service) ForumPosts(ctx context.Context, id int, postIDs []int) ([]forum.Post, error) {
	return s.forum.Client().Posts(ctx, id, postIDs)
}

func (s *Service) ForumTopicAt(ctx context.Context, id, postNumber int) (forum.Detail, error) {
	return s.forum.Client().TopicAt(ctx, id, postNumber)
}
