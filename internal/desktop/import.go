package desktop

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func (s *Service) ImportDeepSeek(ctx context.Context, id, workspaceID, locale string, account bool) (map[string]any, error) {
	return s.importDeepSeek(ctx, id, workspaceID, locale, account, func() (string, error) {
		return application.Get().Dialog.OpenFile().CanChooseFiles(true).AddFilter("DeepSeek ZIP", "*.zip").PromptForSingleSelection()
	})
}

func (s *Service) importDeepSeek(ctx context.Context, id, workspaceID, locale string, account bool, pick func() (string, error)) (map[string]any, error) {
	c, err := s.active()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var archive io.Reader
	var length int64
	if !account {
		unreadable := errors.New("deepseekChatImport/unreadable-archive")
		path, err := pick()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err != nil {
			return nil, unreadable
		}
		if path == "" {
			return nil, nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, unreadable
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return nil, unreadable
		}
		length = info.Size()
		value, err := c.Call(ctx, "deepseekChatImport/limits", nil)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		limits, _ := value.(map[string]any)
		maximum, ok := limits["maxUploadBytes"].(float64)
		if err != nil || !ok || maximum < 1 || float64(int64(maximum)) != maximum {
			return nil, errors.New("deepseekChatImport/unsupported")
		}
		if length > int64(maximum) {
			return nil, errors.New("deepseekChatImport/too-large")
		}
		// Native mobile pickers can ignore the extension filter. Check the
		// central directory on the same handle, without extracting any entries.
		if _, err := zip.NewReader(f, length); err != nil {
			return nil, errors.New("deepseekChatImport/invalid-archive")
		}
		archive = io.NewSectionReader(f, 0, length)
	}
	result, err := c.Import(ctx, workspaceID, locale, archive, length, func(event map[string]any) { s.emit("import:"+id, event) })
	if err == nil {
		return result, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// The Host can include file paths and private account details in diagnostics.
	if failure, ok := errors.AsType[*dsh.RemoteError](err); ok {
		switch failure.Code {
		case "deepseekChatImport/busy", "deepseekChatImport/signed-out", "deepseekChatImport/no-chat-account",
			"deepseekChatImport/no-chat-user", "deepseekChatImport/export-timeout", "deepseekChatImport/account-request-failed",
			"deepseekChatImport/export-failed", "deepseekChatImport/download-failed", "deepseekChatImport/staging-failed",
			"deepseekChatImport/too-large", "deepseekChatImport/unreadable-archive", "deepseekChatImport/missing-manifest",
			"deepseekChatImport/missing-index", "deepseekChatImport/unsupported-version", "deepseekChatImport/no-conversations",
			"deepseekChatImport/workspace-not-found":
			return nil, errors.New(failure.Code)
		}
	}
	return nil, errors.New("deepseekChatImport/interrupted")
}
