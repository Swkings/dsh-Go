package desktop

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/gateway"
	"golang.org/x/crypto/ssh"
)

type SpeechTarget struct {
	Generation string             `json:"generation"`
	Host       string             `json:"host"`
	Catalog    *dsh.SpeechCatalog `json:"catalog"`
	Bridge     string             `json:"bridge"`
}

func (s *Service) speechTarget() (*dsh.Client, SpeechTarget, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.activeLocked()
	if err != nil {
		return nil, SpeechTarget{}, err
	}
	target := SpeechTarget{Generation: strconv.FormatUint(s.connectionGeneration, 10), Host: c.SpeechHost()}
	switch link := s.tunnel.(type) {
	case *gateway.Session:
		target.Host = link.Name
	case *ssh.Client:
		target.Host = "SSH · " + link.RemoteAddr().String()
	}
	return c, target, nil
}

func (s *Service) SpeechCatalog(ctx context.Context) (SpeechTarget, error) {
	c, target, err := s.speechTarget()
	if err != nil {
		return SpeechTarget{}, err
	}
	target.Catalog, err = c.SpeechCatalog(ctx)
	if err != nil {
		return SpeechTarget{}, speechError(err)
	}
	target.Bridge = c.SpeechBridge(ctx)
	if _, err := s.speechClient(target.Generation); err != nil {
		return SpeechTarget{}, err
	}
	return target, nil
}

func (s *Service) speechClient(generation string) (*dsh.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != strconv.FormatUint(s.connectionGeneration, 10) {
		return nil, dsh.ErrSpeechChanged
	}
	return s.activeLocked()
}

func (s *Service) SpeechFollow(ctx context.Context, generation string) error {
	c, err := s.speechClient(generation)
	if err != nil {
		return err
	}
	return speechError(c.SpeechFollow(ctx, func(snapshot *dsh.SpeechCatalog) {
		if ctx.Err() == nil {
			s.emit("speech:"+generation, snapshot)
		}
	}))
}

func (s *Service) SpeechPrepare(ctx context.Context, generation, provider, source string) error {
	c, err := s.speechClient(generation)
	if err != nil {
		return err
	}
	return speechError(c.SpeechPrepare(ctx, provider, source))
}

func (s *Service) SpeechCancelPreparation(ctx context.Context, generation, provider string) error {
	c, err := s.speechClient(generation)
	if err != nil {
		return err
	}
	return speechError(c.SpeechCancelPreparation(ctx, provider))
}

func (s *Service) SpeechConfigure(ctx context.Context, generation, provider, language string) error {
	c, err := s.speechClient(generation)
	if err != nil {
		return err
	}
	return speechError(c.SpeechConfigure(ctx, provider, language))
}

func (s *Service) SpeechTranscribe(ctx context.Context, generation, provider, location, language, audio string) (string, error) {
	c, err := s.speechClient(generation)
	if err != nil {
		return "", err
	}
	text, err := c.SpeechTranscribe(ctx, provider, location, language, audio)
	if err != nil {
		return "", speechError(err)
	}
	if _, err := s.speechClient(generation); err != nil {
		return "", err
	}
	return text, nil
}

// Neither upstream errors nor a provider echo of an audio request should
// appear in Wails errors or logs.
func speechError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, dsh.ErrSpeechChanged) {
		return dsh.ErrSpeechChanged
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("speech/timeout")
	}
	if errors.Is(err, context.Canceled) {
		return errors.New("speech/interrupted")
	}
	if status, ok := errors.AsType[*dsh.HTTPError](err); ok && (status.Status == http.StatusUnauthorized || status.Status == http.StatusForbidden) {
		return errors.New("speech/unauthorized")
	}
	code := err.Error()
	if e, ok := errors.AsType[*dsh.RemoteError](err); ok {
		code = e.Code
	}
	switch code {
	case "speech/permission-denied", "speech/interrupted", "speech/timeout":
		return errors.New(code)
	case "speech/invalid-audio", "speech/too-large", "speech/no-credential", "speech/sign-in-required",
		"speech/unauthorized", "speech/insufficient-balance", "speech/rate-limited", "speech/busy",
		"speech/unavailable", "speech/transcription-failed", "speech/rejected", "speech/upstream-unreachable":
		return errors.New(code)
	}
	return errors.New("speech/request-failed")
}

func (s *Service) SpeechCreate(ctx context.Context, generation, workspaceID string) (string, error) {
	client, err := s.speechClient(generation)
	if err != nil {
		return "", err
	}
	if workspaceID != "" && !validChatChoice(workspaceID) {
		return "", errors.New("speech/rejected")
	}
	if err := ctx.Err(); err != nil {
		return "", speechError(err)
	}
	// A call was confirmed for this workspace. Never retry in the Host default.
	id, err := client.Create(ctx, "", workspaceID)
	if _, current := s.speechClient(generation); current != nil {
		return "", current
	}
	if canceled := ctx.Err(); canceled != nil {
		return "", speechError(canceled)
	}
	return id, speechError(err)
}

// A call belongs to both its confirmed host and the live conversation.
// Resuming the same session after a reset does not renew this consent.
func (s *Service) SpeechSend(ctx context.Context, generation, id, scope, text, requestID string) error {
	client, target, err := s.chatTarget(id)
	if err != nil || target.key != scope {
		return dsh.ErrSpeechChanged
	}
	if current, err := s.speechClient(generation); err != nil || current != client {
		return dsh.ErrSpeechChanged
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(target.ctx, cancel)
	defer stop()
	err = client.Prompt(ctx, id, text, requestID)
	if target.ctx.Err() != nil {
		return dsh.ErrSpeechChanged
	}
	return speechError(err)
}
