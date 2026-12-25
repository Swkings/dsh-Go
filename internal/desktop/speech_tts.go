package desktop

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type SpeechVoiceTarget struct {
	Generation string   `json:"generation"`
	Host       string   `json:"host"`
	Target     string   `json:"target"`
	Voices     []string `json:"voices"`
}

// The speech bridge does not depend on the optional recognition bundle.
func (s *Service) SpeechVoices(ctx context.Context) (SpeechVoiceTarget, error) {
	c, target, err := s.speechTarget()
	if err != nil {
		return SpeechVoiceTarget{}, err
	}
	kind, err := c.SpeechCredential(ctx)
	if _, current := s.speechClient(target.Generation); current != nil {
		return SpeechVoiceTarget{}, current
	}
	if ctx.Err() != nil {
		return SpeechVoiceTarget{}, speechError(ctx.Err())
	}
	if err != nil {
		return SpeechVoiceTarget{}, speechError(err)
	}
	result := SpeechVoiceTarget{
		Generation: target.Generation + "/" + kind, Host: target.Host, Target: kind, Voices: []string{},
	}
	if kind == "account" || kind == "api-key" {
		result.Voices = []string{"stella", "tide"}
	}
	return result, nil
}

func (s *Service) SpeechSynthesize(ctx context.Context, generation, voice, text string) (string, error) {
	id, target, ok := strings.Cut(generation, "/")
	if !ok {
		return "", dsh.ErrSpeechChanged
	}
	c, err := s.speechClient(id)
	if err != nil {
		return "", err
	}
	pcm, err := c.SpeechSynthesize(ctx, target, voice, text)
	var result string
	if err == nil {
		result = base64.StdEncoding.EncodeToString(pcm)
	}
	if _, current := s.speechClient(id); current != nil {
		return "", current
	}
	if ctx.Err() != nil {
		return "", speechError(ctx.Err())
	}
	return result, speechError(err)
}
