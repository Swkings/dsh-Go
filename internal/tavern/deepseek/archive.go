package deepseek

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrExport = errors.New("tavern/deepseek-export")
var ErrChanged = errors.New("tavern/migration-changed")

// Same per-file limit as packages/dsh_tavern/lib/src/io/deepseek_export.dart.
const maxSessionBytes = 128 << 20

type Archive struct {
	file    *zip.ReadCloser
	entries map[string]*zip.File
	order   []string
	updated map[string]time.Time
}

type Summary struct {
	ID, Title    string
	MessageCount int
	UpdatedAt    time.Time
	digest       [sha256.Size]byte
}

func Open(path string) (*Archive, error) {
	f, err := zip.OpenReader(path)
	if err != nil {
		return nil, ErrExport
	}
	a := &Archive{file: f, entries: map[string]*zip.File{}, updated: map[string]time.Time{}}
	var index *zip.File
	for _, entry := range f.File {
		if !entry.Mode().IsRegular() {
			continue
		}
		if entry.Name == "chat_session_index.json" {
			index = entry
			continue
		}
		name, ok := strings.CutPrefix(entry.Name, "chat_sessions/")
		if !ok || strings.Contains(name, "/") {
			continue
		}
		id, ok := strings.CutSuffix(name, ".json")
		if !ok || id == "" || !utf8.ValidString(id) {
			continue
		}
		if a.entries[id] == nil {
			a.order = append(a.order, id)
		}
		a.entries[id] = entry
	}
	if len(a.order) == 0 {
		f.Close()
		return nil, ErrExport
	}
	var rows []any
	if _, ok := decode(index, &rows); ok {
		for _, value := range rows {
			row, _ := value.(object)
			if at := timestamp(row["updated_at"]); !at.IsZero() {
				a.updated[str(row["id"])] = at
			}
		}
	}
	return a, nil
}

func (a *Archive) Close() error { return a.file.Close() }

func decode(f *zip.File, out any) ([sha256.Size]byte, bool) {
	var zero [sha256.Size]byte
	if f == nil || f.UncompressedSize64 > maxSessionBytes {
		return zero, false
	}
	r, err := f.Open()
	if err != nil {
		return zero, false
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxSessionBytes+1))
	if err != nil || len(data) > maxSessionBytes || !utf8.Valid(data) {
		return zero, false
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	dec.UseNumber()
	if dec.Decode(out) != nil || dec.Decode(new(any)) != io.EOF {
		return zero, false
	}
	return sha256.Sum256(data), true
}

// Only retain the summaries between the picker and the user's confirmation.
func (a *Archive) List(ctx context.Context) ([]Summary, error) {
	list := []Summary{}
	for _, id := range a.order {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var row object
		hash, ok := decode(a.entries[id], &row)
		if !ok {
			continue
		}
		c := conversation(row)
		if len(c.Messages) == 0 {
			continue
		}
		at := a.updated[id]
		if at.IsZero() {
			at = c.Messages[len(c.Messages)-1].At
		}
		list = append(list, Summary{ID: id, Title: c.Title, MessageCount: len(c.Messages), UpdatedAt: at, digest: hash})
	}
	slices.SortStableFunc(list, func(a, b Summary) int { return cmp.Compare(b.MessageCount, a.MessageCount) })
	return list, ctx.Err()
}

func (a *Archive) Read(expected Summary) (Conversation, error) {
	var row object
	hash, ok := decode(a.entries[expected.ID], &row)
	if !ok || hash != expected.digest {
		return Conversation{}, ErrChanged
	}
	return conversation(row), nil
}
