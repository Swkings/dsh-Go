//go:build ios || (linux && !android)

package mobile

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type shareInbox struct {
	mu         sync.Mutex
	directory  string
	id, folder string
	transfer   inboxTransfer
}

// Ignore unknown directories and incomplete writes. Only this app's signed
// extension creates these UUID folders in its dedicated App Group.
var sealedFolder = regexp.MustCompile(`^(text-|photos-|documents-|mixed-|\.)(?i:[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12})$`)

func (q *shareInbox) advance() {
	if q.directory == "" || q.id != "" {
		return
	}
	entries, err := os.ReadDir(q.directory)
	if err != nil {
		return
	}
	var oldest time.Time
	var name string
	for _, entry := range entries {
		if !entry.IsDir() || !sealedFolder.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if entry.Name()[0] == '.' {
			if time.Since(info.ModTime()) > 24*time.Hour {
				_ = os.RemoveAll(filepath.Join(q.directory, entry.Name()))
			}
			continue
		}
		if name == "" || info.ModTime().Before(oldest) {
			name = entry.Name()
			oldest = info.ModTime()
		}
	}
	if name == "" {
		return
	}
	kind, _, _ := strings.Cut(name, "-")
	q.folder = filepath.Join(q.directory, name)
	q.id = kind + ":ios-" + rand.Text()
	offerReplay(q.id)
}

func (q *shareInbox) discard() {
	q.transfer.close()
	if q.folder != "" {
		_ = os.RemoveAll(q.folder)
		q.folder = ""
	}
}

func (q *shareInbox) activate(directory string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.directory != directory {
		// A background transition or an explicit document open can race
		// WebView startup. An unopened share still belongs to the extension.
		if q.transfer.root != nil {
			q.discard()
		}
		q.folder = ""
		if q.id != "" {
			withdrawReplay(q.id)
		}
		q.directory, q.id = directory, ""
	}
	q.advance()
}

// A completed read can release the files immediately. Defer the next offer
// until the preview closes, so it can never supersede the user's decision.
func (q *shareInbox) finish(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.id != id || id == "" {
		return
	}
	q.discard()
	q.id = ""
	withdrawReplay(id)
	q.advance()
}

func (q *shareInbox) read(id string, accept bool) ([]byte, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.id != id || q.folder == "" {
		return nil, errReplayStale
	}
	if !accept {
		q.discard()
		return nil, nil
	}
	if q.transfer.root == nil {
		kind, _, _ := strings.Cut(id, ":")
		raw, err := q.transfer.begin(q.folder, kind)
		if err != nil || kind == "text" {
			q.discard()
		}
		return raw, err
	}
	return q.transfer.next()
}
