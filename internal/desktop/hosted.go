package desktop

import (
	"context"
	"errors"
	"runtime"

	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var hostedClipboard = errors.New("hosted/clipboard")

func (s *Service) PublishHosted(ctx context.Context, reviewed share.Draft, ttl string, confirmed bool) (share.HostedItem, error) {
	return s.hosted.Publish(ctx, reviewed, ttl, confirmed)
}

func (s *Service) HostedLinks() ([]share.HostedItem, error) {
	return s.hosted.Links()
}

func (s *Service) CopyHosted(id string) error {
	link, err := s.hosted.URL(id)
	if err != nil {
		return err
	}
	if !copyLink(link) {
		return hostedClipboard
	}
	return nil
}

func copyLink(link string) bool {
	clipboard := application.Get().Clipboard
	if !clipboard.SetText(link) {
		return false
	}
	// The Android JNI setter returns void even on a failed clipboard write.
	if runtime.GOOS == "android" {
		if got, ok := clipboard.Text(); !ok || got != link {
			return false
		}
	}
	return true
}

func (s *Service) OpenHosted(ctx context.Context, id string) (*share.Replay, error) {
	if id != "" {
		return s.hosted.Open(ctx, id)
	}
	text, ok := application.Get().Clipboard.Text()
	if !ok {
		return nil, hostedClipboard
	}
	return s.hosted.OpenClipboard(ctx, text)
}

func (s *Service) DeleteHosted(id string, confirmed bool) (share.HostedItem, error) {
	return s.hosted.Delete(id, confirmed)
}

func (s *Service) UndoDeleteHosted(id string, deleteAt int64) error {
	return s.hosted.UndoDelete(id, deleteAt)
}
