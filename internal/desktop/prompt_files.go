package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

// Chunking keeps WebView messages small. Only the file currently being
// staged needs a seekable copy, including for a legacy Host's 404 fallback.
type PromptChunk struct {
	Upload string `json:"upload"`
	Name   string `json:"name"`
	Size   int    `json:"size"`
	Offset int    `json:"offset"`
	Data   string `json:"data"`
}

type pendingFile struct {
	session, name  string
	size, received int
	chunks         []fileChunk
}

type fileChunk struct {
	offset int
	data   []byte
}

// A declared length from the page does not reserve memory. The HTTP reader
// can rewind the received chunks without joining them into a second copy.
func (f *pendingFile) ReadAt(dst []byte, off int64) (int, error) {
	pos := int(off)
	index := sort.Search(len(f.chunks), func(i int) bool { return f.chunks[i].offset > pos }) - 1
	n := 0
	for len(dst) > n && pos < f.received {
		chunk := f.chunks[index]
		size := copy(dst[n:], chunk.data[pos-chunk.offset:])
		pos += size
		n += size
		index++
	}
	if n < len(dst) {
		return n, io.EOF
	}
	return n, nil
}

func (s *Service) PromptConnection() (string, error) {
	_, generation, err := s.clientConnection()
	return generation, err
}

func (s *Service) DiscardPromptFile(upload string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.promptFiles, upload)
}

var invalidPart = errors.New("dsh/file-invalid")

func (s *Service) appendFile(connection, id string, part PromptChunk) (*dsh.Client, io.ReadSeeker, error) {
	const maxChunk = 1 << 20
	if strings.TrimSpace(id) == "" || part.Upload == "" || strings.TrimSpace(part.Name) == "" || strings.ContainsAny(part.Name, "/\\\x00") ||
		len(part.Data) > base64.StdEncoding.EncodedLen(maxChunk) || part.Size <= 0 || part.Size > 200<<20 || part.Offset < 0 || part.Offset >= part.Size {
		return nil, nil, invalidPart
	}
	data, err := base64.StdEncoding.DecodeString(part.Data)
	if err != nil || len(data) == 0 || len(data) > maxChunk || len(data) > part.Size-part.Offset ||
		len(part.Data) != base64.StdEncoding.EncodedLen(len(data)) {
		return nil, nil, invalidPart
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.activeLocked()
	if err != nil || connection != strconv.FormatUint(s.connectionGeneration, 10) {
		return nil, nil, errDisconnected
	}
	held := len(data)
	for _, f := range s.promptFiles {
		held += f.received
	}
	if held > 400<<20 {
		return nil, nil, errors.New("dsh/file-too-large")
	}
	pending := s.promptFiles[part.Upload]
	if part.Offset == 0 && pending == nil {
		if s.promptFiles == nil {
			s.promptFiles = make(map[string]*pendingFile)
		}
		pending = &pendingFile{session: id, name: part.Name, size: part.Size}
		s.promptFiles[part.Upload] = pending
	}
	if pending == nil || pending.session != id || pending.name != part.Name || pending.size != part.Size || pending.received != part.Offset {
		return nil, nil, invalidPart
	}
	pending.chunks = append(pending.chunks, fileChunk{part.Offset, data})
	pending.received += len(data)
	if pending.received < part.Size {
		return c, nil, nil
	}
	delete(s.promptFiles, part.Upload)
	return c, io.NewSectionReader(pending, 0, int64(part.Size)), nil
}

func (s *Service) StagePromptFile(ctx context.Context, connection, id string, part PromptChunk) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	c, data, err := s.appendFile(connection, id, part)
	if err != nil || data == nil {
		return "", err
	}
	receipt, err := c.StagePromptFile(ctx, id, part.Name, data)
	if current, _, _ := s.clientConnection(); current != c {
		return "", errDisconnected
	}
	return receipt, err
}

func (s *Service) SendWithFiles(ctx context.Context, connection, id, text, requestID string, images []dsh.Image, receipts []string) error {
	c, generation, err := s.clientConnection()
	if err != nil || generation != connection {
		return errDisconnected
	}
	err = c.PromptWithAttachments(ctx, id, text, requestID, images, receipts)
	if err != nil {
		c.ReportPromptRefusal(ctx, id, requestID, err)
	}
	return publicFailure(err)
}
