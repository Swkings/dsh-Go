package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/tavern"
)

func (s *Service) TavernPrompts(cardID, id string) (tavern.PromptSettings, error) {
	return s.tavern.Prompts(cardID, id)
}

func (s *Service) TavernSetPrompts(cardID, id string, choice tavern.PromptChoice) (tavern.PromptSettings, error) {
	return s.tavern.SetPrompts(cardID, id, choice)
}

func (s *Service) TavernImportPreset(ctx context.Context) (*tavern.Preset, error) {
	name, raw, err := s.imports.read(ctx, "preset", s.native().TavernPreset, "*.json")
	if err != nil || name == "" {
		return nil, err
	}
	preset, err := s.tavern.ImportPreset(name, raw)
	return &preset, err
}
