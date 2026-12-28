package desktop

import (
	"context"
	"errors"

	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *Service) TavernPreviewMigration(ctx context.Context, archive bool) (*tavern.MigrationPreview, error) {
	if s.imports.pick != nil {
		if !archive {
			return nil, errors.New("share/dialog")
		}
		return s.imports.preview(ctx, &s.tavern)
	}
	picker := application.Get().Dialog.OpenFile().CanChooseDirectories(!archive).CanChooseFiles(archive)
	if archive {
		picker.AddFilter(s.native().TavernBackup, "*.zip")
	}
	path, err := picker.PromptForSingleSelection()
	if err != nil || path == "" {
		return nil, err
	}
	preview, err := s.tavern.Preview(ctx, path)
	return &preview, err
}

func (s *Service) TavernConfirmMigration(ctx context.Context, id string) error {
	return s.TavernConfirmMigrationWithHistory(ctx, id, false, false)
}

func (s *Service) TavernConfirmMigrationBindings(ctx context.Context, id string) error {
	return s.TavernConfirmMigrationWithHistory(ctx, id, true, false)
}

func (s *Service) TavernConfirmMigrationWithHistory(
	ctx context.Context, id string, enableBindings, includeHistory bool,
) error {
	if s.imports.pick != nil {
		return s.imports.confirm(ctx, &s.tavern, id, enableBindings, includeHistory)
	}
	return s.tavern.ConfirmMigrationWithHistory(ctx, id, enableBindings, includeHistory)
}

func (s *Service) TavernBooks(cardID, id string) ([]tavern.BookInfo, error) {
	return s.tavern.Books(cardID, id)
}

func (s *Service) TavernUseBook(cardID, id, book string, enabled bool) error {
	return s.tavern.UseBook(cardID, id, book, enabled)
}

func (s *Service) TavernImportBook(ctx context.Context) (string, error) {
	name, raw, err := s.imports.read(ctx, "book", s.native().Book, "*.json")
	if err != nil || name == "" {
		return "", err
	}
	return s.tavern.ImportBook(raw)
}

func (s *Service) TavernExportBook(cardID, id string) (bool, error) {
	data, err := s.tavern.ExportBook(cardID, id)
	if err != nil {
		return false, err
	}
	return s.saveTavernFile(data, "lorebook", "json")
}

func (s *Service) TavernBookAuthorDrafts() ([]tavern.PackAuthorDraft, error) {
	return s.tavern.BookAuthorDrafts()
}

func (s *Service) TavernSaveAuthorBook(draftID string, revision int, bookID string) (tavern.BookInfo, error) {
	return s.tavern.SaveAuthorBook(draftID, revision, bookID)
}

func (s *Service) TavernSaveAuthorCard(cardID, draftID string, revision int) (string, error) {
	return s.tavern.SaveAuthorCard(cardID, draftID, revision)
}

func (s *Service) TavernSaveCardAuthorBook(
	cardID, draftID string,
	revision int,
	bookID string,
) (tavern.BookInfo, error) {
	return s.tavern.SaveCardAuthorBook(cardID, draftID, revision, bookID)
}
