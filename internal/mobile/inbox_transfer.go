//go:build ios || (linux && !android)

package mobile

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"syscall"
	"unicode/utf16"
	"unicode/utf8"
)

// An iOS extension seals its own directory before the app can see it.
// Only numbered files are opened. A sender's name never becomes a path.
type inboxItem struct {
	Name, MIME string
	index      int
}

type inboxTransfer struct {
	root      *os.Root
	items     []inboxItem
	file      *os.File
	remaining int64
}

func (t *inboxTransfer) close() {
	if t.file != nil {
		t.file.Close()
	}
	if t.root != nil {
		t.root.Close()
	}
	*t = inboxTransfer{}
}

func (t *inboxTransfer) open(name string) (*os.File, error) {
	// Root.OpenFile can follow a symlink to another member within the root.
	// Only accept the regular file the extension placed at this exact slot.
	entry, err := t.root.Lstat(name)
	if err != nil || !entry.Mode().IsRegular() {
		return nil, errReplayRead
	}
	file, err := t.root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errReplayRead
	}
	if stat, err := file.Stat(); err != nil || !os.SameFile(entry, stat) {
		file.Close()
		return nil, errReplayRead
	}
	return file, nil
}

func (t *inboxTransfer) begin(folder, kind string) ([]byte, error) {
	dir, err := os.OpenRoot(folder)
	if err != nil {
		return nil, errReplayRead
	}
	t.root = dir
	file, err := t.open("manifest.json")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, replayFileLimit+1))
	var manifest struct {
		Text    string
		Subject string
		Files   []inboxItem
		Skipped []json.RawMessage
	}
	if err != nil || len(data) > replayFileLimit || !utf8.Valid(data) || json.Unmarshal(data, &manifest) != nil || len(manifest.Skipped) > 0 {
		return nil, errReplayRead
	}
	if len(manifest.Files) > 9 {
		return nil, errors.New("share/too-many")
	}
	text := ComposeSharedText(manifest.Text, manifest.Subject)
	if len(utf16.Encode([]rune(text))) > 200000 {
		return nil, errors.New("share/too-large")
	}
	var photos, docs []inboxItem
	for i, item := range manifest.Files {
		item.index = i
		if item.image() {
			photos = append(photos, item)
		} else {
			docs = append(docs, item)
		}
	}
	t.items = append(photos, docs...)
	var header []byte
	switch {
	case kind == "text" && len(t.items) == 0:
	case kind == "mixed" && len(photos) > 0 && len(docs) > 0:
		header = []byte{byte(len(photos)), byte(len(docs))}
	case kind == "photos" && len(photos) > 0 && len(docs) == 0, kind == "documents" && len(docs) > 0 && len(photos) == 0:
		header = []byte{byte(len(t.items))}
	default:
		return nil, errReplayRead
	}
	return append(header, text...), nil
}

func (item inboxItem) image() bool { return item.MIME == "image/jpeg" || item.MIME == "image/png" }

func (t *inboxTransfer) next() ([]byte, error) {
	if len(t.items) == 0 {
		return nil, errReplayStale
	}
	item := t.items[0]
	if t.file == nil {
		f, err := t.open("part-" + strconv.Itoa(item.index))
		if err != nil {
			return nil, err
		}
		t.file = f
		info, err := f.Stat()
		if err != nil || info.Size() == 0 {
			return nil, errReplayRead
		}
		if info.Size() > sharedFileMax || item.image() && info.Size() > 20<<20 {
			return nil, errors.New("share/too-large")
		}
		t.remaining = info.Size()
		if !item.image() {
			return []byte(item.Name), nil
		}
	}
	// Documents have an empty end frame. Images mark their final data block.
	n := min(t.remaining, sharedChunkSize)
	data := make([]byte, n+1)
	if _, err := io.ReadFull(t.file, data[1:]); err != nil {
		return nil, errReplayRead
	}
	t.remaining -= n
	last := t.remaining == 0
	if last && (item.image() || n == 0) {
		t.file.Close()
		t.file = nil
		t.items = t.items[1:]
	}
	if !item.image() {
		return data[1:], nil
	}
	if item.MIME == "image/png" {
		data[0] |= 1
	}
	if last {
		data[0] |= 2
	}
	return data, nil
}
