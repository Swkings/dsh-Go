package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/Swkings/dsh-Go/internal/remote/transfer"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type UploadTarget struct {
	ID       string `json:"id"`
	HostName string `json:"hostName"`
}

func (s *Service) CloudUploadTarget() *UploadTarget {
	link := s.cloudLink()
	if !link.Live() || !link.Has(remote.WorkspaceUpload) {
		return nil
	}
	return &UploadTarget{ID: link.ID(), HostName: link.HostName}
}

func (s *Service) CloudUpload(ctx context.Context, target, sessionID, requestID string) (*remote.UploadedFile, error) {
	link := s.cloudLink()
	return uploadPicked(ctx, link, target, sessionID, func() (string, error) {
		return application.Get().Dialog.OpenFile().CanChooseFiles(true).SetTitle(s.native().WorkspaceUpload).PromptForSingleSelection()
	}, func() bool { return s.cloudLink().RPC == link.RPC }, func(percent int, committing bool) {
		s.emit("cloudUpload:progress", map[string]any{"id": requestID, "percent": percent, "committing": committing})
	})
}

// The WebView cannot choose a local path. Bind the dialog and each operation
// to the same live connection, even if the user changes Host while selecting.
func uploadPicked(ctx context.Context, link transfer.Link, target, sessionID string, pick func() (string, error), current func() bool, progress func(int, bool)) (*remote.UploadedFile, error) {
	if !link.Live() || !link.Has(remote.WorkspaceUpload) {
		return nil, remote.ErrUploadUnsupported
	}
	if link.ID() != target {
		return nil, errors.New("UPLOAD_HOST_CHANGED")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := pick()
	if err != nil {
		return nil, errors.New("UPLOAD_PICKER_FAILED")
	}
	if path == "" {
		return nil, nil
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if !current() || !link.Live() {
		return nil, errors.New("UPLOAD_HOST_CHANGED")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, remote.ErrUploadRead
	}
	source, err := os.Open(path)
	if err != nil {
		return nil, remote.ErrUploadRead
	}
	defer source.Close()
	info, err = source.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, remote.ErrUploadRead
	}
	size := info.Size()
	previous := -1
	report := func(sent int64, committing bool) {
		percent := int(sent * 100 / max(1, size))
		if committing || percent != previous {
			previous = percent
			progress(percent, committing)
		}
	}
	file, err := remote.UploadWorkspace(ctx, link, sessionID, filepath.Base(path), size, source, report)
	if err != nil {
		return nil, err
	}
	if !current() {
		return nil, remote.ErrUploadUnknown
	}
	return file, nil
}
