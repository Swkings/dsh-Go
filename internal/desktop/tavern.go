package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/Swkings/dsh-Go/internal/tavern"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *Service) TavernShelf() ([]tavern.Character, error) {
	return s.tavern.Shelf()
}

func (s *Service) TavernImportCard() (*tavern.Card, error) {
	path, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).
		AddFilter(s.native().Card, "*.json;*.png;*.charx").PromptForSingleSelection()
	if err != nil || path == "" {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	card, err := s.tavern.Import(raw)
	return &card, err
}

func (s *Service) TavernCreateCard(name, description, greeting string) (tavern.Card, error) {
	raw, err := json.Marshal(map[string]any{
		"spec": "chara_card_v3", "spec_version": "3.0",
		"data": map[string]any{"name": name, "description": description, "first_mes": greeting},
	})
	if err != nil {
		return tavern.Card{}, err
	}
	return s.tavern.Import(raw)
}

func (s *Service) TavernUpdateCard(card tavern.Card) error {
	return s.tavern.UpdateCard(card)
}

func (s *Service) TavernExportCard(cardID string, original bool) (bool, error) {
	data, ext, err := s.tavern.ExportCard(cardID, original)
	if err != nil {
		return false, err
	}
	return saveTavernFile(data, "character", ext)
}

func (s *Service) TavernNewChat(cardID, user string) (tavern.Chat, error) {
	return s.tavern.New(cardID, user, "")
}

func (s *Service) TavernImportChat(cardID string) (*tavern.Chat, error) {
	path, err := application.Get().Dialog.OpenFile().CanChooseFiles(true).
		AddFilter(s.native().Chat, "*.jsonl").PromptForSingleSelection()
	if err != nil || path == "" {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("tavern/no-header")
	}
	chat, err := s.tavern.New(cardID, "", string(data))
	return &chat, err
}

func (s *Service) TavernChat(cardID, id string) (tavern.Chat, error) {
	return s.tavern.Open(cardID, id)
}

func (s *Service) TavernSearch(cardID, id, query string) ([]tavern.SearchHit, error) {
	return s.tavern.Search(cardID, id, query)
}

func (s *Service) TavernExportChat(cardID, id string, original bool) (bool, error) {
	export := s.tavern.Export
	if original {
		export = s.tavern.Original
	}
	data, err := export(cardID, id)
	if err != nil {
		return false, err
	}
	return saveTavernFile(data, "chat", "jsonl")
}

func saveTavernFile(data []byte, name, ext string) (bool, error) {
	if mobilePlatform {
		return mobile.SaveDocument(name+"."+ext, data)
	}
	path, err := application.Get().Dialog.SaveFile().SetFilename(name+"."+ext).
		AddFilter("SillyTavern", "*."+ext).PromptForSingleSelection()
	if err != nil || path == "" {
		return false, err
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) TavernSend(ctx context.Context, cardID, id, text, requestID string, channel tavern.Channel) (tavern.Chat, error) {
	return s.tavern.Generate(ctx, cardID, id, text, channel, func(delta string) { s.emit("tavern:"+requestID, delta) })
}

func (s *Service) TavernChange(cardID, id string, target int, action, text string) (tavern.Chat, error) {
	return s.tavern.Change(cardID, id, target, action, text)
}

func (s *Service) TavernRegenerate(ctx context.Context, cardID, id string, node int, requestID string, channel tavern.Channel) (tavern.Chat, error) {
	return s.tavern.Regenerate(ctx, cardID, id, node, channel, func(delta string) { s.emit("tavern:"+requestID, delta) })
}
