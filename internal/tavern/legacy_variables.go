package tavern

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// Keep JSON values intact, including explicit nulls and integers that would
// lose precision if a migration round-tripped them through macro evaluation.
func (m *migration) currentGlobals() (fields, error) {
	path := filepath.Join(m.root, globalsFile)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fields{}, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, errStale
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if _, err = parseGlobals(raw); err != nil {
		return nil, err
	}
	var values fields
	err = json.Unmarshal(raw, &values)
	return values, err
}

func (m *migration) stageGlobals(incoming fields) error {
	if len(incoming) == 0 {
		return nil
	}
	current, err := m.currentGlobals()
	if err != nil {
		return err
	}
	for k := range incoming {
		if _, exists := current[k]; exists {
			delete(incoming, k)
			m.preview.Skipped++
		}
	}
	m.globals = incoming
	m.preview.Globals = len(incoming)
	// The conflict set can change without changing the displayed count.
	data := encoded(incoming)
	if _, err := parseGlobals(data); err != nil {
		return errBackup
	}
	sum := sha256.Sum256(data)
	m.digest += hex.EncodeToString(sum[:])
	return nil
}

func (m *migration) publishGlobals(ctx context.Context) error {
	current, err := m.currentGlobals()
	if err != nil {
		return err
	}
	for k, v := range m.globals {
		if _, exists := current[k]; exists {
			return errStale
		}
		current[k] = v
	}
	data := encoded(current)
	if err := ctx.Err(); err != nil {
		return err
	}
	return save(filepath.Join(m.root, globalsFile), data)
}
