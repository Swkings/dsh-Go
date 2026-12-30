package desktop

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/wailsapp/wails/v3/pkg/application"
)

var companionChanged = errors.New("companion/store-changed")

func (s *Service) Companion(ctx context.Context, operation string, body map[string]any) (any, error) {
	if strings.HasPrefix(operation, "light") {
		return s.lightChat(ctx, operation, body)
	}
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
	if err := s.notes.prepare(operation, params); err != nil {
		return nil, err
	}
	// Workbook bytes stay in Go until the owner selects an export target.
	op := operation
	switch operation {
	case "taskWorkbook":
		return nil, errors.New("companion/task-forbidden")
	case "exportTaskWorkbook":
		op = "taskWorkbook"
	}
	value, err := c.Companion(ctx, op, params)
	update := operation == "state" && body == nil && err == nil && s.widget != nil
	if update {
		// No Host I/O under switchMu. Keep the connection current through
		// the synchronous widget write.
		s.switchMu.Lock()
		defer s.switchMu.Unlock()
	}
	if current, version, _ := s.clientConnection(); current != c || version != generation {
		return nil, companionChanged
	}
	if err != nil {
		return nil, err
	}
	switch operation {
	case "task", "createTask", "cancelTask", "amendTask", "runTaskForeground":
		if err := s.notes.project(value); err != nil {
			// A locked local vault must not hide a confirmed Host result or
			// prevent the owner from viewing and cancelling an existing task.
			value["foregroundStorageError"] = true
		}
		if s.clientForConnection(generation) != c {
			return nil, companionChanged
		}
	}
	if operation == "exportTaskWorkbook" {
		name := filepath.Base(strings.ReplaceAll(value["relativePath"].(string), "\\", "/"))
		if !filepath.IsLocal(name) || !strings.EqualFold(filepath.Ext(name), ".xlsx") || strings.ContainsAny(name, ":\x00") {
			return nil, errors.New("companion/task-invalid-request")
		}
		saved, err := s.saveCompanion(ctx, generation, name, "XLSX", value["content"].([]byte))
		if err != nil {
			return nil, err
		}
		return map[string]bool{"saved": saved}, nil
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
	return s.saveCompanion(ctx, generation, "DSH Go Companion.json", "JSON", data)
}

func (s *Service) saveCompanion(ctx context.Context, generation, name, format string, data []byte) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if s.clientForConnection(generation) == nil {
		return false, companionChanged
	}
	if s.exportFile != nil {
		return s.exportFile.SaveDocument(name, data)
	}
	app := application.Get()
	path, err := app.Dialog.SaveFile().SetFilename(name).AddFilter(format, "*."+strings.ToLower(format)).
		AttachToWindow(app.Window.Current()).PromptForSingleSelection()
	if err != nil {
		return false, errors.New("export/dialog-failed")
	}
	if path == "" {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if s.clientForConnection(generation) == nil {
		return false, companionChanged
	}
	if os.WriteFile(path, data, 0600) != nil {
		return false, errors.New("export/write-failed")
	}
	return true, nil
}
