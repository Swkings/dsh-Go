package desktop

import (
	"context"
	"errors"
	"maps"
	"os"

	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var companionChanged = errors.New("companion/store-changed")

func (s *Service) Companion(ctx context.Context, operation string, body map[string]any) (any, error) {
	c, generation, err := s.clientConnection()
	if err != nil {
		return nil, err
	}
	if operation != "state" && body["connection"] != generation {
		return nil, companionChanged
	}
	if operation == "watchSignals" || operation == "stopSignals" {
		if operation == "watchSignals" && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return s.companionWatch(c, operation, body)
	}
	// This window's connection id never travels to the Host.
	params := maps.Clone(body)
	delete(params, "connection")
	value, err := c.Companion(ctx, operation, params)
	update := operation == "state" && body == nil && err == nil && s.widget != nil
	if update {
		// No Host I/O under switchMu. Keep the connection current through
		// the synchronous Android widget write.
		s.switchMu.Lock()
		defer s.switchMu.Unlock()
	}
	if current, version, _ := s.clientConnection(); current != c || version != generation {
		return nil, companionChanged
	}
	if err != nil {
		return nil, err
	}
	if operation == "state" {
		value["connection"] = generation
		if update {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			delete(value, "widgetError")
			if !s.widget(mobile.CompanionActivity(value)) {
				value["widgetError"] = "companion/widget-failed"
			}
		}
	}
	return value, nil
}

func (s *Service) ExportCompanion(ctx context.Context, connection, storeID string, revision int64) (bool, error) {
	c, generation, err := s.clientConnection()
	if err != nil {
		return false, err
	}
	if connection != generation {
		return false, companionChanged
	}
	data, err := c.CompanionExport(ctx, storeID, revision)
	if err != nil {
		return false, err
	}
	if current, _, _ := s.clientConnection(); current != c {
		return false, companionChanged
	}
	const name = "DSH Go Companion.json"
	if s.exportFile != nil {
		return s.exportFile.SaveDocument(name, data)
	}
	app := application.Get()
	path, err := app.Dialog.SaveFile().SetFilename(name).AddFilter("JSON", "*.json").
		AttachToWindow(app.Window.Current()).PromptForSingleSelection()
	if err != nil {
		return false, errors.New("export/dialog-failed")
	}
	if path == "" {
		return false, nil
	}
	if current, _, _ := s.clientConnection(); current != c {
		return false, companionChanged
	}
	if os.WriteFile(path, data, 0600) != nil {
		return false, errors.New("export/write-failed")
	}
	return true, nil
}
