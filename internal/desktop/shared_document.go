package desktop

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"strconv"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

// Only an accepted draft can survive re-authentication to the same peer.
// Its first staging request pins the chat even after a reconnect.
type sharedDraftFile struct {
	preview *mobile.OpenedFile
	name    string
	size    int
	data    *os.File
	session string
	staging bool
}

var errSharedStale = errors.New("share/stale")

func (s *Service) reviewDocumentLocked(owner *mobile.OpenedFile, chunk *mobile.SharedChunk, data *os.File) {
	if s.sharedFiles == nil {
		s.sharedFiles = make(map[string]*sharedDraftFile)
	}
	chunk.Handle = rand.Text()
	s.sharedFiles[chunk.Handle] = &sharedDraftFile{preview: owner, name: chunk.Name, size: chunk.Size, data: data}
}

func (s *Service) dropSharedFilesLocked(owner *mobile.OpenedFile) {
	s.discardSharedFilesLocked(func(file *sharedDraftFile) bool {
		return owner == nil || file.preview == owner
	})
}

func (s *Service) discardSharedFilesLocked(discard func(*sharedDraftFile) bool) {
	for key, d := range s.sharedFiles {
		if discard(d) {
			d.data.Close()
			delete(s.sharedFiles, key)
		}
	}
}

func (s *Service) unloadSharePage() {
	s.mu.Lock()
	s.sharedAttachments = nil
	s.dropSharedFilesLocked(nil)
	s.mu.Unlock()
}

// KeepSharedDocuments is a local, atomic promotion. It cannot read a URI,
// select files from another review, or send anything to a Host.
func (s *Service) KeepSharedDocuments(handles []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := s.sharedAttachments
	if _, err := s.activeLocked(); err != nil || owner == nil || !owner.Current() || len(handles) == 0 || len(handles) > owner.DocumentCount {
		return errSharedStale
	}
	seen := make(map[string]bool, len(handles))
	for _, handle := range handles {
		if seen[handle] {
			return errSharedStale
		}
		seen[handle] = true
		if file := s.sharedFiles[handle]; file == nil || file.preview != owner {
			return errSharedStale
		}
	}
	for _, handle := range handles {
		s.sharedFiles[handle].preview = nil
	}
	return nil
}

func (s *Service) ReleaseSharedDocument(handle string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if file := s.sharedFiles[handle]; file != nil && file.preview == nil {
		delete(s.sharedFiles, handle)
		file.data.Close()
	}
}

func (s *Service) StageSharedDocument(ctx context.Context, connection, id, handle string) (string, error) {
	s.mu.Lock()
	client, err := s.activeLocked()
	if err != nil || connection != strconv.FormatUint(s.connectionGeneration, 10) {
		s.mu.Unlock()
		return "", errDisconnected
	}
	file := s.sharedFiles[handle]
	if file == nil || file.preview != nil || file.staging || id == "" || file.session != "" && file.session != id {
		s.mu.Unlock()
		return "", invalidPart
	}
	file.session, file.staging = id, true
	s.mu.Unlock()

	// A fresh section starts at byte zero on retry, without copying the
	// file or sharing the cursor with a cancelled attempt.
	receipt, err := client.StagePromptFile(ctx, id, file.name, io.NewSectionReader(file.data, 0, int64(file.size)))
	s.mu.Lock()
	defer s.mu.Unlock()
	file.staging = false
	if s.client != client || s.sharedFiles[handle] != file {
		return "", errDisconnected
	}
	return receipt, err
}
