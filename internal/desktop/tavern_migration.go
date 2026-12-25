package desktop

import (
	"context"
	"os"

	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *Service) TavernPreviewMigration(ctx context.Context, archive bool) (*tavern.MigrationPreview, error) {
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
	return s.tavern.Confirm(ctx, id)
}

func (s *Service) TavernBooks(cardID, id string) ([]tavern.BookInfo, error) {
	return s.tavern.Books(cardID, id)
}

func (s *Service) TavernUseBook(cardID, id, book string, enabled bool) error {
	return s.tavern.UseBook(cardID, id, book, enabled)
}

func (s *Service) TavernImportBook() (string, error) {
	path, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).AddFilter(s.native().Book, "*.json").PromptForSingleSelection()
	if err != nil || path == "" {
		return "", err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return s.tavern.ImportBook(raw)
}

func (s *Service) TavernExportBook(cardID, id string) (bool, error) {
	data, err := s.tavern.ExportBook(cardID, id)
	if err != nil {
		return false, err
	}
	return saveTavernFile(data, "lorebook", "json")
}
