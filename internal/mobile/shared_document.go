package mobile

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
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
		extension := strings.ToLower(filepath.Ext(p.name))
		switch extension {
		case ".txt":
			p.media = "text/plain"
		case ".md":
			p.media = "text/markdown"
		case ".csv":
			p.media = "text/csv"
		case ".json":
			p.media = "application/json"
		case ".pdf":
			p.media = "application/pdf"
		case ".docx", ".xlsx", ".pptx":
			p.media = "application/octet-stream"
		default:
			return nil, errDocument
		}
		stored, err := f.readDocument()
		if err != nil || stored != nil {
			return stored, err
		}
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

const (
	sharedFileMax  = 200 << 20
	sharedBatchMax = 400 << 20
)

// The cache is bound by Android itself. Unlink before the first byte so
// cancellation, process death and host changes leave no readable copy behind.
func sharedTemp(cache string) (*os.File, error) {
	if !filepath.IsAbs(cache) {
		return nil, errDocument
	}
	file, err := os.CreateTemp(cache, "dsh-share-*")
	if err != nil {
		return nil, errDocument
	}
	if os.Remove(file.Name()) != nil {
		file.Close()
		return nil, errDocument
	}
	return file, nil
}

func (f *OpenedFile) readDocument() (*SharedChunk, error) {
	p := f.batch
	var data []byte
	var stored *os.File
	defer func() {
		if stored != nil {
			stored.Close()
		}
	}()
	binary := p.media == "application/pdf" || p.media == "application/octet-stream"
	var size int
	var tail []byte
	for {
		block, err := f.pull()
		if err != nil {
			return nil, err
		}
		if len(block) == 0 {
			break
		}
		if len(block) > sharedChunkSize || size+len(block) > sharedFileMax || p.size+len(block) > sharedBatchMax {
			return nil, errors.New("share/too-large")
		}
		if size == 0 && binary {
			// Keep binary attachments opaque. Check the expected container
			// header only; never parse an archive, macro, link or embedded view.
			if (p.media == "application/pdf" && !bytes.HasPrefix(block, []byte("%PDF-"))) ||
				(p.media == "application/octet-stream" && !bytes.HasPrefix(block, []byte("PK\x03\x04"))) {
				return nil, errDocument
			}
		}
		size += len(block)
		p.size += len(block)
		if !binary && size <= replayFileLimit {
			data = append(data, block...)
			continue
		}
		if p.media == "application/json" {
			return nil, errors.New("share/json-limit")
		}
		if stored == nil {
			stored, err = sharedTemp(p.cache)
			if err != nil {
				return nil, err
			}
			if !binary {
				tail, err = checkTextPart(data)
				if err != nil {
					return nil, err
				}
				if _, err = stored.Write(data); err != nil {
					return nil, errDocument
				}
				data = nil
			}
		}
		if !binary {
			combined := block
			if len(tail) > 0 {
				combined = append(tail, block...)
			}
			tail, err = checkTextPart(combined)
			if err != nil {
				return nil, err
			}
		}
		if _, err = stored.Write(block); err != nil {
			return nil, errDocument
		}
	}
	if size == 0 || len(tail) != 0 {
		return nil, errDocument
	}
	if stored == nil {
		if err := validateDocument(data, p.media); err != nil {
			return nil, err
		}
		if p.preview+size <= replayFileLimit {
			p.document = data
			p.preview += size
			return nil, nil
		}
		// Keep total WebView memory bounded even with many small documents.
		var err error
		stored, err = sharedTemp(p.cache)
		if err != nil {
			return nil, err
		}
		if _, err = stored.Write(data); err != nil {
			return nil, errDocument
		}
	}
	chunk := &SharedChunk{Name: p.name, MediaType: p.media, End: true, Size: size, file: stored}
	stored = nil
	p.index++
	return chunk, nil
}

// A native block can split UTF-8; carry only the unfinished code point.
func checkTextPart(data []byte) ([]byte, error) {
	end := len(data)
	for end > 0 && len(data)-end < utf8.UTFMax && !utf8.RuneStart(data[end-1]) {
		end--
	}
	if end > 0 && !utf8.FullRune(data[end-1:]) {
		end--
	} else {
		end = len(data)
	}
	if !utf8.Valid(data[:end]) {
		return nil, errDocument
	}
	for _, b := range data[:end] {
		if b < 32 && b != '\t' && b != '\n' && b != '\r' {
			return nil, errDocument
		}
	}
	return bytes.Clone(data[end:]), nil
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
