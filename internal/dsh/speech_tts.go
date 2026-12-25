package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// One bridge request is one spoken phrase. The host caps JSON at 64 KiB.
// Bound buffered 24 kHz mono PCM16 too (8 MiB covers almost three minutes).
const (
	speechTextLimit = 64 << 10
	speechPCMLimit  = 8 << 20
)

func (c *Client) SpeechSynthesize(ctx context.Context, target, voice, text string) ([]byte, error) {
	if target != "account" && target != "api-key" {
		return nil, ErrSpeechChanged
	}
	if len(text) > speechTextLimit {
		return nil, errors.New("speech/too-large")
	}
	if voice != "stella" && voice != "tide" || !utf8.ValidString(text) || strings.TrimSpace(text) == "" {
		return nil, errors.New("speech/rejected")
	}
	data, err := json.Marshal(map[string]string{"text": text, "voice": voice})
	if err != nil || len(data) > speechTextLimit {
		return nil, errors.New("speech/too-large")
	}
	// Recheck the billing route before each phrase. The bridge owns the
	// credential and may have switched between an account and an API key.
	actual, err := c.SpeechCredential(ctx)
	if err != nil {
		return nil, err
	}
	if actual != target {
		return nil, ErrSpeechChanged
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	res, err := c.speechPost(ctx, "tts", "application/json", data, time.Minute)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, speechVoiceError(res, target)
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if kind != "application/octet-stream" {
		return nil, errInvalidSpeech
	}
	if res.ContentLength > speechPCMLimit {
		return nil, errors.New("speech/too-large")
	}
	pcm, err := io.ReadAll(io.LimitReader(res.Body, speechPCMLimit+1))
	if err != nil {
		return nil, err
	}
	if len(pcm) > speechPCMLimit {
		return nil, errors.New("speech/too-large")
	}
	if len(pcm) == 0 || len(pcm)%2 != 0 {
		return nil, errInvalidSpeech
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return pcm, nil
}

// A 401 may indicate missing, expired or rejected credentials. Preserve the
// bridge's stable code, never its message or the rejected text.
func speechVoiceError(res *http.Response, target string) error {
	var failure struct {
		Error struct{ Code string }
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err == nil && len(data) <= 4096 && json.Unmarshal(data, &failure) == nil {
		switch failure.Error.Code {
		case "speech/no-credential", "speech/sign-in-required", "speech/unauthorized",
			"speech/insufficient-balance", "speech/rejected", "speech/too-large",
			"speech/rate-limited", "speech/busy", "speech/upstream-unreachable":
			return errors.New(failure.Error.Code)
		}
	}
	switch res.StatusCode {
	case 400, 415:
		return errors.New("speech/rejected")
	case 401:
		if target == "account" {
			return errors.New("speech/sign-in-required")
		}
	case 402:
		return errors.New("speech/insufficient-balance")
	case 413:
		return errors.New("speech/too-large")
	case 429:
		return errors.New("speech/rate-limited")
	case 502:
		return errors.New("speech/upstream-unreachable")
	}
	if res.StatusCode >= 500 && res.StatusCode < 600 {
		return errors.New("speech/busy")
	}
	return &HTTPError{res.StatusCode}
}
