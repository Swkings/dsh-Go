package mobile

import (
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
)

// The first read provides only a count and caption. Each following read
// advances the same native stream, never an address supplied by a WebView.
type sharedAttachments struct {
	id          string
	read        func(string, bool) ([]byte, error)
	pulling     sync.Mutex
	closed      atomic.Bool
	index, size int
	photoSize   int
	preview     int
	cache       string
	media       string
	name        string
	document    []byte
}

type SharedChunk struct {
	Handle    string `json:"handle,omitempty"`
	Size      int    `json:"size,omitempty"`
	file      *os.File
	Name      string `json:"name,omitempty"`
	Data      string `json:"data"`
	MediaType string `json:"mediaType"`
	End       bool   `json:"end"`
}

// TakeFile transfers one anonymous descriptor to the host-scoped draft store.
// Only opaque handles and metadata are ever serialized for these files.
func (c *SharedChunk) TakeFile() *os.File {
	file := c.file
	c.file = nil
	return file
}

func (f *OpenedFile) OwnsAttachments(id string) bool {
	return f != nil && f.batch != nil && f.batch.id == id
}

func (f *OpenedFile) CloseAttachments() {
	if f != nil && f.batch != nil && !f.batch.closed.Swap(true) {
		_, _ = f.batch.read(f.batch.id, false)
	}
}

func (f *OpenedFile) NextAttachment() (*SharedChunk, error) {
	p := f.batch
	if !p.pulling.TryLock() {
		return nil, errReplayStale
	}
	defer p.pulling.Unlock()
	if !f.Current() || p.closed.Load() {
		return nil, errReplayStale
	}
	var chunk *SharedChunk
	var err error
	if p.index >= f.PhotoCount {
		chunk, err = f.documentPart()
	} else {
		var raw []byte
		raw, err = f.pull()
		if err == nil {
			chunk, err = p.chunk(raw)
		}
	}
	if err != nil || p.index == f.PhotoCount+f.DocumentCount {
		f.CloseAttachments()
	}
	return chunk, err
}

func (f *OpenedFile) pull() ([]byte, error) {
	p := f.batch
	raw, err := p.read(p.id, true)
	if !f.Current() || p.closed.Load() {
		return nil, errReplayStale
	}
	return raw, err
}

const sharedChunkSize = 3 << 17

func (p *sharedAttachments) chunk(raw []byte) (*SharedChunk, error) {
	const size = sharedChunkSize
	invalid := errors.New("share/read")
	if len(raw) < 2 || len(raw) > 1+size || raw[0] > 3 {
		return nil, invalid
	}
	media := "image/jpeg"
	if raw[0]&1 == 1 {
		media = "image/png"
	}
	end := raw[0]&2 != 0
	data := raw[1:]
	if !end && len(data) != size {
		return nil, invalid
	}
	if p.photoSize == 0 {
		p.media = http.DetectContentType(data)
	}
	if media != p.media {
		return nil, invalid
	}
	p.photoSize += len(data)
	p.size += len(data)
	if p.photoSize > 20<<20 || p.size > sharedBatchMax {
		return nil, errors.New("share/too-large")
	}
	if end {
		p.photoSize = 0
		p.index++
	}
	return &SharedChunk{Data: base64.StdEncoding.EncodeToString(data), MediaType: media, End: end}, nil
}
