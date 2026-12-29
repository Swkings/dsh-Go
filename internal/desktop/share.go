package desktop

import (
	"errors"

	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// DecodeReplay supports local file inputs on platforms without native Wails
// file dialogs. A path, URL or bare share code is never dereferenced.
func (s *Service) DecodeReplay(text string) (*share.Replay, error) {
	return share.Decode([]byte(text))
}

func (s *Service) OpenReplay() (*share.Replay, error) {
	if mobilePlatform {
		return nil, errors.New("share/unavailable")
	}
	app := application.Get()
	path, err := app.Dialog.OpenFile().CanChooseFiles(true).AddFilter(s.native().Replay, "*.dshgo").
		AttachToWindow(app.Window.Current()).PromptForSingleSelection()
	if err != nil {
		return nil, errors.New("share/dialog")
	}
	if path == "" {
		return nil, nil
	}
	return share.Open(path)
}

func (s *Service) SaveReplay(reviewed share.Draft) (bool, error) {
	if s.exportFile != nil {
		data, err := share.Encode(reviewed)
		if err != nil {
			return false, err
		}
		return s.exportFile.SaveDocument("DSH Go.dshgo", data)
	}
	app := application.Get()
	path, err := app.Dialog.SaveFile().SetFilename("DSH Go.dshgo").AddFilter(s.native().Replay, "*.dshgo").
		AttachToWindow(app.Window.Current()).PromptForSingleSelection()
	if err != nil {
		return false, errors.New("share/dialog")
	}
	if path == "" {
		return false, nil
	}
	err = share.Save(path, reviewed)
	return err == nil, err
}

// PendingReplay exposes only the native offer, never a file URL or path.
func (s *Service) PendingReplay() string {
	if !mobilePlatform {
		return ""
	}
	return s.replay.Pending(func() {
		s.mu.Lock()
		if owner := s.sharedAttachments; owner != nil && !owner.Current() {
			s.dropSharedFilesLocked(owner)
		}
		s.mu.Unlock()
		s.emit("mobile:replay", nil)
	})
}

// The profile itself stays on this side of the bridge. Reading a document
// never contacts the host; only an explicit preview may request its schema.
type OpenedShare struct {
	DocumentCount int           `json:"documentCount,omitempty"`
	PhotoCount    int           `json:"photoCount,omitempty"`
	Replay        *share.Replay `json:"replay,omitempty"`
	Profile       bool          `json:"profile,omitempty"`
	Text          string        `json:"text,omitempty"`
}

func (s *Service) ResolveReplay(id string, accept bool) (*OpenedShare, error) {
	s.mu.Lock()
	generation := s.connectionGeneration
	s.mu.Unlock()
	file, err := s.replay.Resolve(id, accept)
	if err != nil || file == nil {
		return nil, err
	}
	if file.Replay != nil {
		return &OpenedShare{Replay: file.Replay}, nil
	}
	if file.Text != "" || file.OwnsAttachments(id) {
		s.mu.Lock()
		if _, err := s.activeLocked(); err != nil || generation != s.connectionGeneration || !file.Current() {
			s.mu.Unlock()
			file.CloseAttachments()
			return nil, errDisconnected
		}
		if file.OwnsAttachments(id) {
			s.sharedAttachments = file
		}
		s.mu.Unlock()
		return &OpenedShare{Text: file.Text, PhotoCount: file.PhotoCount, DocumentCount: file.DocumentCount}, nil
	}
	return s.holdOpenedProfile(id, generation, file)
}

func (s *Service) ReadSharedAttachment(id string) (*mobile.SharedChunk, error) {
	s.mu.Lock()
	source := s.sharedAttachments
	s.mu.Unlock()
	if !source.OwnsAttachments(id) {
		return nil, errSharedStale
	}
	chunk, err := source.NextAttachment()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sharedAttachments != source || !source.Current() {
		if chunk != nil {
			if file := chunk.TakeFile(); file != nil {
				file.Close()
			}
		}
		return nil, errSharedStale
	}
	if err != nil {
		s.dropSharedFilesLocked(source)
		return nil, err
	}
	if file := chunk.TakeFile(); file != nil {
		s.reviewDocumentLocked(source, chunk, file)
	}
	return chunk, nil
}

func (s *Service) DiscardSharedAttachments(id string) {
	defer mobile.DismissShare(id)
	s.mu.Lock()
	source := s.sharedAttachments
	if !source.OwnsAttachments(id) {
		s.mu.Unlock()
		s.replay.CancelAttachments(id)
		return
	}
	s.sharedAttachments = nil
	s.dropSharedFilesLocked(source)
	s.mu.Unlock()
	source.CloseAttachments()
}
