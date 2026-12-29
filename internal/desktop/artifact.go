package desktop

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/privacy"
)

type ArtifactPreview struct {
	Image   string `json:"image,omitempty"`
	Text    string `json:"text,omitempty"`
	Partial bool   `json:"partial,omitempty"`
}

var (
	errArtifactUnavailable = errors.New("session/artifact-unavailable")
	errArtifactPrivate     = errors.New("session/artifact-private")
)

func (s *Service) withArtifact(ctx context.Context, id, scope string, endSeq int64, name string, run func(context.Context, *dsh.Client) error) error {
	c, target, err := s.chatTarget(id)
	if err != nil || scope != target.key {
		return errDisconnected
	}
	ctx, cancel := commandContext(ctx, target)
	defer cancel()
	err = c.CheckArtifact(ctx, id, target.artifactBase, endSeq, name)
	if stale := staleCommand(ctx, target); stale != nil {
		return stale
	}
	if err != nil {
		return errArtifactUnavailable
	}
	err = run(ctx, c)
	if stale := staleCommand(ctx, target); stale != nil {
		return stale
	}
	if err != nil && !errors.Is(err, errArtifactPrivate) {
		return errArtifactUnavailable
	}
	return err
}

func (s *Service) PreviewArtifact(ctx context.Context, id, scope string, endSeq int64, name string) (ArtifactPreview, error) {
	var preview ArtifactPreview
	err := s.withArtifact(ctx, id, scope, endSeq, name, func(ctx context.Context, c *dsh.Client) error {
		switch strings.ToLower(path.Ext(name)) {
		case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp":
			var err error
			preview.Image, err = previewImage(ctx, c, id, name)
			return err
		}
		// Match the workspace browser's initial text window. Return plain text
		// only, never an active document or a URL that would trigger a fetch.
		v, err := c.Call(ctx, "workspaceFiles/read", map[string]any{
			"workspaceFileScopeId": id, "path": name,
			"range": map[string]any{"offset": 1, "limit": 500},
		})
		if err != nil {
			return err
		}
		page, _ := v.(map[string]any)
		text, ok := page["text"].(string)
		if !ok {
			return errArtifactUnavailable
		}
		if privacy.Sensitive(text) {
			return errArtifactPrivate
		}
		preview.Text, preview.Partial = text, page["eof"] != true
		return nil
	})
	if err != nil {
		return ArtifactPreview{}, err
	}
	return preview, nil
}

func (s *Service) DownloadArtifact(ctx context.Context, id, scope string, endSeq int64, name string) (bool, error) {
	var saved bool
	err := s.withArtifact(ctx, id, scope, endSeq, name, func(ctx context.Context, c *dsh.Client) error {
		var err error
		saved, err = s.downloadFile(ctx, c, id, name)
		return err
	})
	return saved && err == nil, err
}
