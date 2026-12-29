package mobile

import (
	"encoding/base64"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
)

// The first read provides only a count and caption. Each following read
// advances the same native stream, never an address supplied by a WebView.
type sharedPhotos struct {
	id          string
	read        func(string, bool) ([]byte, error)
	pulling     sync.Mutex
	closed      atomic.Bool
	index, size int
	media       string
}

type PhotoChunk struct {
	Data      string `json:"data"`
	MediaType string `json:"mediaType"`
	End       bool   `json:"end"`
}

func (f *OpenedFile) OwnsPhotos(id string) bool {
	return f != nil && f.photos != nil && f.photos.id == id
}

func (f *OpenedFile) ClosePhotos() {
	if f != nil && f.photos != nil && !f.photos.closed.Swap(true) {
		_, _ = f.photos.read(f.photos.id, false)
	}
}

func (f *OpenedFile) NextPhoto() (*PhotoChunk, error) {
	p := f.photos
	if !p.pulling.TryLock() {
		return nil, errReplayStale
	}
	defer p.pulling.Unlock()
	if !f.Current() || p.closed.Load() {
		return nil, errReplayStale
	}
	raw, err := p.read(p.id, true)
	if !f.Current() || p.closed.Load() {
		return nil, errReplayStale
	}
	if err != nil {
		f.ClosePhotos()
		return nil, err
	}
	chunk, err := p.chunk(raw)
	if err != nil || p.index == f.PhotoCount {
		f.ClosePhotos()
	}
	return chunk, err
}

func (p *sharedPhotos) chunk(raw []byte) (*PhotoChunk, error) {
	const size = 3 << 17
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
	if p.size == 0 {
		p.media = http.DetectContentType(data)
	}
	if media != p.media {
		return nil, invalid
	}
	p.size += len(data)
	if p.size > 20<<20 {
		return nil, errors.New("share/too-large")
	}
	if end {
		p.size = 0
		p.index++
	}
	return &PhotoChunk{Data: base64.StdEncoding.EncodeToString(data), MediaType: media, End: end}, nil
}
