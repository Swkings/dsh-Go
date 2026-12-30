package desktop

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
)

// A local tavern stays usable offline. Only the connection generation is
// needed to revoke a pending confirmation when the user switches hosts.
func (s *Service) SpeechSystemGeneration() string {
	_, generation, _ := s.clientConnection()
	return generation
}

func (s *Service) SpeechReadSystem(ctx context.Context, generation, language, text string) error {
	return s.readSystem(ctx, generation, language, text, mobile.StartSystemSpeech)
}

func (s *Service) readSystem(ctx context.Context, generation, language, text string,
	start func(string, string) func(context.Context) error) error {
	if strings.ContainsRune(language, 0) || strings.ContainsRune(text, 0) {
		return errors.New("speech/interrupted")
	}
	if len(text) > 16384 { // IOSCompanionVoiceEngine's UTF-8 limit.
		return errors.New("speech/too-large")
	}
	s.mu.Lock()
	if generation != strconv.FormatUint(s.connectionGeneration, 10) {
		s.mu.Unlock()
		return dsh.ErrSpeechChanged
	}
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	wait := start(language, text)
	s.mu.Unlock()
	if wait == nil {
		return errors.New("speech/system-unavailable")
	}
	return wait(ctx)
}
