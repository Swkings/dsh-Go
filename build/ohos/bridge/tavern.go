//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func (b *bridge) privateDir(ctx context.Context, action string) string {
	raw, err := b.requestNative(ctx, command{Action: action})
	var dir string
	if err != nil || json.Unmarshal([]byte(raw), &dir) != nil || !filepath.IsAbs(dir) || ctx.Err() != nil {
		return ""
	}
	return dir
}

// Library operations can hold a lock while reading StoragePath. Resolve the
// private directory before entering the binding, never inside that callback.
func (b *bridge) prepareStorage(ctx context.Context) bool {
	if b.filesDir.Load() == nil {
		base := b.privateDir(ctx, "import.base")
		if base == "" {
			return false
		}
		b.filesDir.CompareAndSwap(nil, &base)
	}
	return ctx.Err() == nil
}

func (b *bridge) pickTavern(ctx context.Context, kind string) (path, name string, release func(), err error) {
	cache := b.privateDir(ctx, "export.cache")
	if cache == "" {
		return "", "", nil, errors.New("share/dialog")
	}
	dir, err := os.MkdirTemp(cache, "dsh-import-")
	if err != nil {
		return "", "", nil, errors.New("share/read")
	}
	cleanup := func() { os.RemoveAll(dir) }
	defer func() {
		if release == nil {
			cleanup()
		}
	}()
	data, _ := json.Marshal(map[string]string{"kind": kind, "dir": filepath.Base(dir)})
	value := string(data)
	raw, err := b.requestNative(ctx, command{Action: "import.pick", Value: &value})
	var picked struct{ Name, Error string }
	if err != nil || ctx.Err() != nil || json.Unmarshal([]byte(raw), &picked) != nil {
		return "", "", nil, errors.New("share/dialog")
	}
	if kind == "upload" && picked.Error == "WORKSPACE_UPLOAD_TOO_LARGE" {
		return "", "", nil, errors.New(picked.Error)
	}
	switch picked.Error {
	case "share/read":
		return "", "", nil, errors.New("share/read")
	case "":
		if picked.Name == "" {
			return "", "", nil, nil
		}
	default:
		return "", "", nil, errors.New("share/dialog")
	}
	// A picker can suggest a preset name, never a path to open or remove.
	if !filepath.IsLocal(picked.Name) || picked.Name == "." || strings.ContainsAny(picked.Name, "/\\\x00") {
		return "", "", nil, errors.New("share/read")
	}
	if stat, err := os.Lstat(dir); err != nil || !stat.IsDir() {
		return "", "", nil, errors.New("share/read")
	}
	input := filepath.Join(dir, "input")
	if stat, err := os.Lstat(input); err != nil || !stat.Mode().IsRegular() {
		return "", "", nil, errors.New("share/read")
	}
	return input, picked.Name, cleanup, nil
}

func tavernError(message string) string {
	switch message {
	case "share/dialog", "share/read", "share/write":
		return message
	}
	if code, ok := strings.CutPrefix(message, "tavern/"); ok && !strings.ContainsAny(code, "/\r\n") {
		return message
	}
	// A raw I/O error can include the application's private file path.
	return "tavern/storage"
}
