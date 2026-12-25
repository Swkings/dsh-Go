package dsh

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errInvalidSpeech = errors.New("speech/invalid-audio")

// The Host accepts only a 44-byte canonical WAV header followed by mono
// 16 kHz PCM16. Reject metadata chunks so a file cannot leak hidden metadata.
func speechWave(encoded string, maxBytes int, seconds float64) ([]byte, error) {
	limit := min(maxBytes, 44+int(min(600, seconds)*32000))
	if len(encoded) > base64.StdEncoding.EncodedLen(limit) {
		return nil, errors.New("speech/too-large")
	}
	wav, err := base64.StdEncoding.Strict().DecodeString(encoded)
	n := len(wav)
	if err != nil || n < 44+9600 || n > limit || n%2 != 0 || strings.ContainsAny(encoded, "\r\n") {
		return nil, errInvalidSpeech
	}
	order := binary.LittleEndian
	if string(wav[:4]) != "RIFF" || int(order.Uint32(wav[4:])) != n-8 ||
		string(wav[8:16]) != "WAVEfmt " || order.Uint32(wav[16:]) != 16 ||
		order.Uint16(wav[20:]) != 1 || order.Uint16(wav[22:]) != 1 ||
		order.Uint32(wav[24:]) != 16000 || order.Uint32(wav[28:]) != 32000 ||
		order.Uint16(wav[32:]) != 2 || order.Uint16(wav[34:]) != 16 ||
		string(wav[36:40]) != "data" || int(order.Uint32(wav[40:])) != n-44 {
		return nil, errInvalidSpeech
	}
	return wav, nil
}

const speechBridgePath = "/dsh-go/v1/speech"

func (c *Client) SpeechHost() string {
	if c.tunnel != nil {
		return c.tunnel.HostName
	}
	u, _ := url.Parse(c.base)
	return u.Host
}

// The Remote RPC allowlist includes speech/transcribe but no HTTP speech
// bridge. Never fall back to a different client or upload its credentials.
func (c *Client) SpeechCredential(ctx context.Context) (string, error) {
	if c.tunnel != nil {
		return "unavailable", nil
	}
	ctx, release := c.scoped(ctx)
	defer release()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	res, err := c.request(ctx, http.MethodGet, speechBridgePath, nil)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return "unavailable", nil
	}
	if res.StatusCode != http.StatusOK {
		return "", speechVoiceError(res, "")
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	var status struct {
		Version    int    `json:"v"`
		Credential string `json:"credential"`
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 4097))
	if err != nil {
		return "", err
	}
	if kind != "application/json" || len(data) > 4096 || json.Unmarshal(data, &status) != nil {
		return "", errProtocol
	}
	if status.Version != 1 {
		return "unavailable", nil
	}
	switch status.Credential {
	case "account", "api-key":
		return status.Credential, nil
	default:
		return "sign-in-required", nil
	}
}

func (c *Client) SpeechBridge(ctx context.Context) string {
	target, err := c.SpeechCredential(ctx)
	if err != nil {
		return "failed"
	}
	switch target {
	case "account", "api-key":
		return "ready"
	case "unavailable":
		return ""
	default:
		return target
	}
}

// The operation and media type are chosen locally. Both speech routes
// retain the authenticated connection's transport and redirect policy.
func (c *Client) speechPost(ctx context.Context, operation, contentType string, body []byte, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+speechBridgePath+"/"+operation, bytes.NewReader(body))
	if err != nil {
		return nil, errProtocol
	}
	req.Header.Set("Content-Type", contentType)
	req.AddCookie(c.cookie)
	return c.speechHTTP(timeout).Do(req)
}

// This is a separate, explicitly chosen cloud route, never a retry for a
// failed local model.
func (c *Client) bridgeTranscribe(ctx context.Context, encoded string) (string, error) {
	wav, err := speechWave(encoded, 8<<20, 118)
	if err != nil {
		return "", err
	}
	if c.SpeechBridge(ctx) != "ready" {
		return "", ErrSpeechChanged
	}
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	res, err := c.speechPost(ctx, "asr", "audio/wav", wav, 90*time.Second)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(data) > limit {
		return "", errProtocol
	}
	var reply struct {
		Text  *string `json:"text"`
		Error object  `json:"error"`
	}
	if json.Unmarshal(data, &reply) != nil {
		return "", errProtocol
	}
	if res.StatusCode != http.StatusOK {
		return "", remoteError(reply.Error)
	}
	if reply.Text == nil {
		return "", errProtocol
	}
	return strings.TrimSpace(*reply.Text), nil
}
