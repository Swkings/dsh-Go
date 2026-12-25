package desktop

import (
	"context"
	"errors"
	"strconv"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/google/uuid"
)

// Recorder is injected by native hosts that keep recordings out of the WebView.
// Only the private take action may return a WAV for transcription.
type Recorder func(ctx context.Context, action, id string, seconds int) (length int, audio string, err error)

func (s *Service) SpeechRecording(ctx context.Context, generation, id, action string, seconds int) (int, error) {
	switch action {
	case "start":
		if seconds < 1 || seconds > 600 {
			return 0, errors.New("speech/rejected")
		}
	case "stop", "cancel":
		if seconds != 0 {
			return 0, errors.New("speech/rejected")
		}
	default:
		return 0, errors.New("speech/rejected")
	}
	length, _, err := s.recording(ctx, generation, id, action, seconds)
	return length, err
}

func (s *Service) SpeechTranscribeRecording(ctx context.Context, generation, provider, location, language, id string) (string, error) {
	_, audio, err := s.recording(ctx, generation, id, "take", 0)
	if err != nil {
		return "", err
	}
	return s.SpeechTranscribe(ctx, generation, provider, location, language, audio)
}

func (s *Service) recording(ctx context.Context, generation, id, action string, seconds int) (int, string, error) {
	if s.recorder == nil {
		return 0, "", errors.New("speech/unavailable")
	}
	if len(id) != 36 || uuid.Validate(id) != nil {
		return 0, "", errors.New("speech/rejected")
	}
	if _, err := strconv.ParseUint(generation, 10, 64); err != nil {
		return 0, "", dsh.ErrSpeechChanged
	}
	key := generation + ":" + id
	current := func() error {
		// Release is keyed to the original recording even after disconnect.
		if action == "cancel" {
			return nil
		}
		if _, err := s.speechClient(generation); err != nil {
			return err
		}
		return speechError(ctx.Err())
	}
	if err := current(); err != nil {
		if action == "stop" || action == "take" {
			_, _, _ = s.recorder(ctx, "cancel", key, 0)
		}
		return 0, "", err
	}
	length, audio, err := s.recorder(ctx, action, key, seconds)
	if err != nil {
		return 0, "", speechError(err)
	}
	if err := current(); err != nil {
		if action != "take" {
			_, _, _ = s.recorder(ctx, "cancel", key, 0)
		}
		return 0, "", err
	}
	return length, audio, nil
}
