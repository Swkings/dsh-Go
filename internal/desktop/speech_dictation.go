package desktop

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/google/uuid"
)

// Probe carries no authorization. A start must name the route the user
// confirmed, and iOS rechecks that route after all permission prompts.
func (s *Service) SpeechDictation(ctx context.Context, generation, id, action, language string) (string, error) {
	return s.dictate(ctx, generation, id, action, language, mobile.StartDictation)
}

func (s *Service) dictate(ctx context.Context, generation, id, action, language string,
	start func(string, string, string) func(context.Context, func(string)) (string, error)) (string, error) {
	switch action {
	case "probe", "device", "apple", "finish":
	default:
		return "", errors.New("speech/rejected")
	}
	if len(id) != 36 || uuid.Validate(id) != nil || language == "" || strings.ContainsRune(language, 0) {
		return "", errors.New("speech/rejected")
	}
	s.mu.Lock()
	if generation != strconv.FormatUint(s.connectionGeneration, 10) {
		s.mu.Unlock()
		return "", dsh.ErrSpeechChanged
	}
	if ctx.Err() != nil {
		s.mu.Unlock()
		return "", errors.New("speech/interrupted")
	}
	wait := start(action, generation+":"+id, language)
	s.mu.Unlock()
	if wait == nil {
		return "", errors.New("speech/dictation-unavailable")
	}
	text, err := wait(ctx, func(partial string) {
		if ctx.Err() == nil && generation == s.SpeechSystemGeneration() {
			s.emit("dictation:"+id, partial)
		}
	})
	if generation != s.SpeechSystemGeneration() {
		return "", dsh.ErrSpeechChanged
	}
	if ctx.Err() != nil {
		return "", errors.New("speech/interrupted")
	}
	if err != nil {
		switch err.Error() {
		case "speech/dictation-unavailable", "speech/dictation-denied", "speech/dictation-failed":
			return "", err
		}
		return "", speechError(err)
	}
	return text, nil
}
