package desktop

import (
	"errors"
	"runtime"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

// PetOverlay is deliberately separate from the workshop archive API. Only
// the installed active pet may be shown outside the app.
func (s *Service) PetOverlay(action string, size int, paused bool, mood string) (mobile.PetStatus, error) {
	if runtime.GOOS != "android" {
		return mobile.PetStatus{}, nil
	}
	s.overlayMu.Lock()
	defer s.overlayMu.Unlock()
	switch action {
	case "status", "disable", "settings":
		return mobile.PetControl(action, nil, nil), nil
	case "enable", "sync":
	default:
		return mobile.PetStatus{}, errors.New("pet/invalid-command")
	}
	switch mood {
	case "idle", "thinking", "working", "attention", "notification", "error":
	default:
		return mobile.PetStatus{}, errors.New("pet/invalid-mood")
	}
	if size != 60 && size != 86 && size != 120 {
		return mobile.PetStatus{}, errors.New("pet/invalid-size")
	}
	dir, err := workshopDir()
	if err != nil {
		return mobile.PetStatus{}, err
	}
	animation, sheet, err := s.workshop.OverlayAnimation(dir, mood, size, paused)
	if err != nil {
		mobile.PetControl("disable", nil, nil)
		return mobile.PetStatus{}, err
	}
	return mobile.PetControl(action, animation, sheet), nil
}
