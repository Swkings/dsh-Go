package mobile

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/privacy"
	"github.com/Swkings/dsh-Go/internal/share"
)

var errDocument = errors.New("share/document")

// Validate each full text before giving the WebView a single chunk: a
// private value or invalid UTF-8 sequence can cross any native boundary.
func (f *OpenedFile) documentPart() (*SharedChunk, error) {
	p := f.batch
	if len(p.document) == 0 {
		raw, err := f.pull()
		if err != nil {
			return nil, err
		}
		p.name = string(raw)
		if len(raw) > 255 || !utf8.Valid(raw) || privacy.UnsafeLabel(p.name) ||
			strings.ContainsAny(p.name, "/\\:*?\"<>|") || strings.HasPrefix(p.name, ".") {
			return nil, errDocument
		}
		switch strings.ToLower(filepath.Ext(p.name)) {
		case ".txt":
			p.media = "text/plain"
		case ".md":
			p.media = "text/markdown"
		case ".csv":
			p.media = "text/csv"
		case ".json":
			p.media = "application/json"
		default:
			return nil, errDocument
		}
		var data []byte
		for {
			block, err := f.pull()
			if err != nil {
				return nil, err
			}
			if len(block) == 0 {
				break
			}
			if len(block) > sharedChunkSize || p.size+len(block) > replayFileLimit {
				return nil, errors.New("share/too-large")
			}
			data = append(data, block...)
			p.size += len(block)
		}
		if err := validateDocument(data, p.media); err != nil {
			return nil, err
		}
		p.document = data
	}
	n := min(len(p.document), sharedChunkSize)
	data := base64.StdEncoding.EncodeToString(p.document[:n])
	p.document = p.document[n:]
	end := len(p.document) == 0
	if end {
		p.document = nil
		p.index++
	}
	return &SharedChunk{Name: p.name, Data: data, MediaType: p.media, End: end}, nil
}

func validateDocument(raw []byte, media string) error {
	if len(raw) == 0 || !utf8.Valid(raw) {
		return errDocument
	}
	for _, b := range raw {
		if b < 32 && b != '\t' && b != '\n' && b != '\r' {
			return errDocument
		}
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
	if text == "" {
		return errDocument
	}
	if privacy.Sensitive(text) || share.ContainsSocialInvite(text) {
		return errors.New("share/private")
	}
	if media == "application/json" && !json.Valid([]byte(text)) {
		return errDocument
	}
	if strings.HasPrefix(text, "{") {
		var envelope struct{ DSHGo json.RawMessage }
		if json.Unmarshal([]byte(text), &envelope) == nil && envelope.DSHGo != nil {
			return errDocument
		}
	}
	return nil
}
