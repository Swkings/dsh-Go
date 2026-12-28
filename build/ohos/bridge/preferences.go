//go:build server && ohos

package main

import (
	"context"
	"errors"
	"os"
)

// The document picker only stages a private copy. Keep original preferences
// out of ArkWeb and verify the copy was released before allowing a preview.
func (b *bridge) pickPreferences(ctx context.Context) ([]byte, error) {
	path, _, release, err := b.pickTavern(ctx, "preferences")
	if err != nil || path == "" {
		return nil, err
	}
	data, err := os.ReadFile(path)
	release()
	if _, check := os.Lstat(path); !os.IsNotExist(check) {
		return nil, errors.New("preferences/import-cleanup")
	}
	if err != nil {
		return nil, errors.New("share/read")
	}
	return data, ctx.Err()
}
