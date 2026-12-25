package desktop

import (
	"os"
	"path/filepath"

	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *Service) TavernPrompts(cardID, id string) (tavern.PromptSettings, error) {
	return s.tavern.Prompts(cardID, id)
}

func (s *Service) TavernSetPrompts(cardID, id string, choice tavern.PromptChoice) (tavern.PromptSettings, error) {
	return s.tavern.SetPrompts(cardID, id, choice)
}

func (s *Service) TavernImportPreset() (*tavern.Preset, error) {
	path, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).
		AddFilter(s.native().TavernPreset, "*.json").PromptForSingleSelection()
	if err != nil || path == "" {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	preset, err := s.tavern.ImportPreset(filepath.Base(path), raw)
	return &preset, err
}
