package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// File versions identify one snapshot across multiple 1 MiB RPC windows.
func readFile(ctx context.Context, c *dsh.Client, scope, path string, out io.Writer, limit int64) error {
	var version string
	var offset int64
	for {
		value, err := c.Call(ctx, "workspaceFiles/readBytes", map[string]any{
			"workspaceFileScopeId": scope, "path": path,
			"options": map[string]any{"range": map[string]any{"offset": offset, "length": 1 << 20}},
		})
		if err != nil {
			return err
		}
		page, _ := value.(map[string]any)
		next, _ := page["version"].(string)
		if next != "" {
			if version != "" && version != next {
				return errors.New("workspace-file/changed")
			}
			version = next
		}
		data, ok := page["data"].([]byte)
		if !ok {
			raw, valid := page["data"].(string)
			if !valid {
				return errors.New("workspace-file/invalid-data")
			}
			data, err = base64.StdEncoding.DecodeString(raw)
			if err != nil {
				return errors.New("workspace-file/invalid-data")
			}
		}
		offset += int64(len(data))
		if limit > 0 && offset > limit {
			return errors.New("workspace-file/too-large")
		}
		if _, err := out.Write(data); err != nil {
			return errors.New("workspace-file/write-failed")
		}
		if page["eof"] == true {
			return nil
		}
		if len(data) == 0 {
			return errors.New("workspace-file/incomplete")
		}
	}
}

func (s *Service) PreviewImage(ctx context.Context, scope, path string) (string, error) {
	c, err := s.active()
	if err != nil {
		return "", err
	}
	return previewImage(ctx, c, scope, path)
}

func previewImage(ctx context.Context, c *dsh.Client, scope, path string) (string, error) {
	var data bytes.Buffer
	if err := readFile(ctx, c, scope, path, &data, 20<<20); err != nil {
		return "", err
	}
	kind := http.DetectContentType(data.Bytes())
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp":
		return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(data.Bytes()), nil
	}
	return "", errors.New("workspace-file/unsupported-image")
}

func (s *Service) DownloadFile(ctx context.Context, scope, path string) (bool, error) {
	c, err := s.active()
	if err != nil {
		return false, err
	}
	return s.downloadFile(ctx, c, scope, path)
}

func (s *Service) downloadFile(ctx context.Context, c *dsh.Client, scope, path string) (bool, error) {
	name := filepath.Base(strings.ReplaceAll(path, "\\", "/"))
	if s.exportFile != nil {
		return s.exportFile(name, func(target string) error {
			_, err := saveDownload(ctx, c, scope, path, target)
			return err
		})
	}
	target, err := application.Get().Dialog.SaveFile().SetFilename(name).PromptForSingleSelection()
	if err != nil || target == "" {
		return false, err
	}
	return saveDownload(ctx, c, scope, path, target)
}

func saveDownload(ctx context.Context, c *dsh.Client, scope, path, target string) (bool, error) {
	// A remote error, host change or cancellation must leave an existing file intact.
	temp, err := os.CreateTemp(filepath.Dir(target), ".dsh-download-*")
	if err != nil {
		return false, errors.New("workspace-file/write-failed")
	}
	defer os.Remove(temp.Name())
	err = readFile(ctx, c, scope, path, temp, 0)
	closed := temp.Close()
	if err != nil {
		return false, err
	}
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if closed != nil || os.Rename(temp.Name(), target) != nil {
		return false, errors.New("workspace-file/write-failed")
	}
	return true, nil
}
