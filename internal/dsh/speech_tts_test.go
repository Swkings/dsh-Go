package dsh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Swkings/dsh-Go/internal/remote"
)

func TestSpeechVoiceRoutes(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		reply, target string
	}{
		{`{"v":1,"credential":"account"}`, "account"},
		{`{"v":1,"credential":"api-key"}`, "api-key"},
		{`{"v":1,"credential":null}`, "sign-in-required"},
		{`{"v":1,"credential":"private"}`, "sign-in-required"},
		{`{"v":2,"credential":"account"}`, "unavailable"},
	} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != speechBridgePath || r.Method != "GET" {
				t.Error("unsupported or changed route received text")
			}
			io.WriteString(w, tc.reply)
		})
		if target, err := c.SpeechCredential(ctx); err != nil || target != tc.target {
			t.Fatal("wrong status", tc.target, err)
		}
		chosen := "account"
		if chosen == tc.target {
			chosen = "api-key"
		}
		if _, err := c.SpeechSynthesize(ctx, chosen, "tide", "placeholder"); !errors.Is(err, ErrSpeechChanged) {
			t.Fatal("credential change ignored")
		}
	}
	tunneled := &Client{tunnel: &remote.Session{}}
	if target, err := tunneled.SpeechCredential(ctx); err != nil || target != "unavailable" {
		t.Fatal("HTTP route advertised on RPC session")
	}
	if _, err := tunneled.SpeechSynthesize(ctx, "account", "stella", "test"); !errors.Is(err, ErrSpeechChanged) {
		t.Fatal("remote fallback attempted")
	}
}

func TestSpeechVoiceRequest(t *testing.T) {
	var posted atomic.Int32
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case speechBridgePath:
			io.WriteString(w, `{"v":1,"credential":"account"}`)
		case speechBridgePath + "/tts":
			posted.Add(1)
			var body map[string]string
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" ||
				json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 2 ||
				body["text"] != "说明\n🙂" || body["voice"] != "tide" {
				t.Error("unexpected TTS payload")
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(make([]byte, 3))
			w.(http.Flusher).Flush()
			w.Write(make([]byte, 5))
		default:
			t.Error("unexpected request")
		}
	})
	for _, tc := range []struct{ voice, text, want string }{
		{"stella", " \n ", "speech/rejected"},
		{"invalid", "test", "speech/rejected"},
		{"tide", "\xff", "speech/rejected"},
		{"stella", strings.Repeat("a", speechTextLimit+1), "speech/too-large"},
		{"stella", strings.Repeat("\"", speechTextLimit/2), "speech/too-large"},
	} {
		if _, err := c.SpeechSynthesize(t.Context(), "account", tc.voice, tc.text); err == nil || err.Error() != tc.want {
			t.Fatal("accepted invalid speech payload")
		}
	}
	pcm, err := c.SpeechSynthesize(t.Context(), "account", "tide", "说明\n🙂")
	if err != nil || !bytes.Equal(pcm, make([]byte, 8)) || posted.Load() != 1 {
		t.Fatal("unexpected transfer or repeated submission", err)
	}
}

func TestSpeechVoiceUnavailable(t *testing.T) {
	for _, status := range []int{404, 403, 200} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Error("failed status check dispatched text")
			}
			w.WriteHeader(status)
			io.WriteString(w, strings.Repeat(" ", 4096)+`{"v":1,"credential":"account"}`)
		})
		target, err := c.SpeechCredential(t.Context())
		if status == 404 {
			if target != "unavailable" || err != nil {
				t.Fatal("missing optional endpoint reported as error")
			}
		} else if err == nil || target != "" {
			t.Fatal("denied or oversized probe reported as available")
		}
	}
}

func TestSpeechVoiceFailures(t *testing.T) {
	for _, tc := range []struct {
		status         int
		response, want string
	}{
		{401, `{"error":{"code":"speech/no-credential","message":"private"}}`, "speech/no-credential"},
		{401, "private", "speech/sign-in-required"},
		{400, "private", "speech/rejected"},
		{402, "", "speech/insufficient-balance"},
		{413, "", "speech/too-large"},
		{429, `{"error":{"code":"private"}}`, "speech/rate-limited"},
		{502, `{"error":{"code":"speech/busy"}}`, "speech/busy"},
		{502, strings.Repeat("x", 5000), "speech/upstream-unreachable"},
		{503, "", "speech/busy"},
		{200, `{"error":{"message":"private"}}`, "speech/invalid-audio"},
	} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method == "GET" {
				io.WriteString(w, `{"v":1,"credential":"account"}`)
				return
			}
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.response)
		})
		pcm, err := c.SpeechSynthesize(t.Context(), "account", "stella", "placeholder")
		if pcm != nil || err == nil || err.Error() != tc.want {
			t.Fatal("incorrect translation of upstream failure", tc.status)
		}
	}
}

func TestSpeechVoiceRejectBrokenPCM(t *testing.T) {
	for _, mode := range []string{"empty", "odd", "truncated", "oversize", "redirect"} {
		t.Run(mode, func(t *testing.T) {
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && r.URL.Path == speechBridgePath {
					io.WriteString(w, `{"v":1,"credential":"api-key"}`)
					return
				}
				if r.URL.Path != speechBridgePath+"/tts" {
					t.Error("followed TTS redirect")
					return
				}
				w.Header().Set("Content-Type", "application/octet-stream")
				switch mode {
				case "odd":
					w.Write(make([]byte, 3))
				case "truncated":
					w.Header().Set("Content-Length", "8")
					w.Write(make([]byte, 4))
				case "oversize":
					w.(http.Flusher).Flush()
					w.Write(make([]byte, speechPCMLimit+2))
				case "redirect":
					http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
				}
			})
			pcm, err := c.SpeechSynthesize(t.Context(), "api-key", "stella", "placeholder")
			if pcm != nil || err == nil {
				t.Fatal("returned incomplete or invalid PCM")
			}
			if mode == "oversize" && err.Error() != "speech/too-large" {
				t.Fatal("ignored chunked size limit")
			}
		})
	}
}

func TestSpeechVoiceCancelledBeforeProbe(t *testing.T) {
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("cancelled call was sent") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if pcm, err := c.SpeechSynthesize(ctx, "account", "stella", "test"); pcm != nil || !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled request made progress")
	}
}
