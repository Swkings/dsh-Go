package tavern

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type fields = map[string]json.RawMessage

func encoded(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

func pngPayloads(content []byte) ([]byte, []byte, error) {
	var outer, data fields
	if json.Unmarshal(content, &outer) != nil || json.Unmarshal(outer["data"], &data) != nil {
		return nil, nil, errCard
	}
	outer = maps.Clone(outer)
	outer["spec"] = encoded("chara_card_v2")
	outer["spec_version"] = encoded("2.0")
	for _, key := range []string{"nickname", "creator_notes_multilingual", "source", "group_only_greetings", "creation_date", "modification_date", "assets"} {
		delete(data, key)
	}
	outer["data"] = encoded(data)
	return encoded(outer), content, nil
}

// The imported container remains available byte for byte. The current JSON
// edits only the fields this editor owns and keeps unrecognized extensions.
func (l *Library) UpdateCard(card Card) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if strings.TrimSpace(card.Name) == "" {
		return errCard
	}
	dir, err := l.directory(card.ID)
	if err != nil {
		return err
	}
	raw, err := l.currentCard(dir)
	if err != nil {
		return err
	}
	changes := cardFields(card)
	if card.Alternates == nil {
		delete(changes, "alternate_greetings")
	}
	current, err := applyCardFields(raw, changes)
	if err != nil {
		return err
	}
	return save(filepath.Join(dir, "card.json"), current)
}

func cardFields(card Card) fields {
	return fields{
		"name": encoded(card.Name), "nickname": encoded(card.Nickname),
		"description": encoded(card.Description), "personality": encoded(card.Personality),
		"scenario": encoded(card.Scenario), "first_mes": encoded(card.Greeting),
		"mes_example": encoded(card.Examples), "alternate_greetings": encoded(card.Alternates),
		"system_prompt": encoded(card.System), "post_history_instructions": encoded(card.After),
	}
}

func applyCardFields(raw []byte, changes fields) ([]byte, error) {
	var outer, data fields
	if json.Unmarshal(raw, &outer) != nil {
		return nil, errCard
	}
	if outer["spec"] == nil {
		data = maps.Clone(outer)
	} else if json.Unmarshal(outer["data"], &data) != nil || data == nil {
		return nil, errCard
	}
	if string(outer["spec"]) != `"chara_card_v3"` {
		outer["spec"] = encoded("chara_card_v3")
		outer["spec_version"] = encoded("3.0")
	}
	maps.Copy(data, changes)
	data["modification_date"] = encoded(time.Now().Unix())
	outer["data"] = encoded(data)
	return encoded(outer), nil
}

func (l *Library) currentCard(dir string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "card.json"))
	if errors.Is(err, os.ErrNotExist) {
		container, err := os.ReadFile(filepath.Join(dir, "card"))
		if err != nil {
			return nil, err
		}
		return cardJSON(container)
	}
	return raw, err
}

func (l *Library) ExportCard(id string, original bool) ([]byte, string, error) {
	dir, err := l.directory(id)
	if err != nil {
		return nil, "", err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "card"))
	if err != nil {
		return nil, "", err
	}
	ext := format(raw)
	if original {
		return raw, ext, nil
	}
	current, err := os.ReadFile(filepath.Join(dir, "card.json"))
	if errors.Is(err, os.ErrNotExist) {
		return raw, ext, nil
	}
	if err != nil {
		return nil, "", err
	}
	current, err = cardContainer(raw, current)
	return current, ext, err
}

func cardContainer(raw, current []byte) ([]byte, error) {
	switch format(raw) {
	case "png":
		return pngCard(raw, current)
	case "charx":
		return charx(raw, current)
	}
	return current, nil
}

// ModelDirectory scopes local assets to an existing card. They never become
// part of its exported JSON, PNG or CHARX container.
func (l *Library) ModelDirectory(id string) (string, error) {
	dir, err := l.directory(id)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(filepath.Join(dir, "card")); err != nil {
		return "", err
	}
	return filepath.Join(dir, "live2d"), nil
}
