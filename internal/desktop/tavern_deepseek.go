package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/Swkings/dsh-Go/internal/tavern/deepseek"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type DeepSeekPreview struct {
	ID       string            `json:"id"`
	Sessions []DeepSeekSession `json:"sessions"`
}

type DeepSeekSession struct {
	ID           string                   `json:"id"`
	Title        string                   `json:"title"`
	MessageCount int                      `json:"messageCount"`
	UpdatedAt    string                   `json:"updatedAt"`
	Imported     *tavern.DeepSeekImported `json:"imported,omitempty"`
}

type deepSeekSelection struct {
	id, path string
	sessions map[string]deepseek.Summary
}

func (s *Service) TavernPreviewDeepSeek(ctx context.Context) (*DeepSeekPreview, error) {
	p := &s.imports
	if !p.mu.TryLock() {
		return nil, errors.New("share/dialog")
	}
	defer p.mu.Unlock()
	p.discard()
	var path string
	var err error
	if p.pick != nil {
		path, _, p.release, err = p.pick(ctx, "backup")
	} else {
		path, err = application.Get().Dialog.OpenFile().CanChooseFiles(true).AddFilter("DeepSeek ZIP", "*.zip").PromptForSingleSelection()
	}
	defer func() {
		if p.deepSeek == nil {
			p.discard()
		}
	}()
	if err != nil || path == "" {
		return nil, err
	}
	a, err := deepseek.Open(path)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	list, err := a.List(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := s.tavern.DeepSeekImported(list)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	preview := &DeepSeekPreview{ID: rand.Text(), Sessions: []DeepSeekSession{}}
	pick := &deepSeekSelection{preview.ID, path, make(map[string]deepseek.Summary, len(list))}
	for _, item := range list {
		row := DeepSeekSession{ID: item.ID, Title: item.Title, MessageCount: item.MessageCount}
		if !item.UpdatedAt.IsZero() {
			row.UpdatedAt = item.UpdatedAt.UTC().Format(time.RFC3339Nano)
		}
		if prev, ok := existing[item.ID]; ok {
			row.Imported = &prev
		}
		preview.Sessions = append(preview.Sessions, row)
		pick.sessions[item.ID] = item
	}
	p.deepSeek = pick
	return preview, nil
}

func (s *Service) TavernDiscardDeepSeek(id string) {
	p := &s.imports
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.deepSeek != nil && p.deepSeek.id == id {
		p.discard()
	}
}

// Only a preview issued by this document can resolve a path. A second
// attempt must review the file again, including after a failed confirmation.
func (s *Service) TavernImportDeepSeek(ctx context.Context, id string, ids []string) ([]tavern.DeepSeekImported, error) {
	p := &s.imports
	if !p.mu.TryLock() {
		return nil, errors.New("share/dialog")
	}
	defer p.mu.Unlock()
	pick := p.deepSeek
	if pick == nil || pick.id != id {
		return nil, deepseek.ErrChanged
	}
	defer p.discard()
	selected := make([]deepseek.Summary, 0, len(ids))
	for _, key := range ids {
		summary, ok := pick.sessions[key]
		if !ok {
			return nil, deepseek.ErrChanged
		}
		selected = append(selected, summary)
		delete(pick.sessions, key)
	}
	if len(selected) == 0 {
		return nil, deepseek.ErrChanged
	}
	a, err := deepseek.Open(pick.path)
	if err != nil {
		return nil, deepseek.ErrChanged
	}
	defer a.Close()
	return s.tavern.ImportDeepSeek(ctx, a, selected)
}
