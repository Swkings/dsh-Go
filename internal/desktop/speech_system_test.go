package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func TestSystemSpeechOffline(t *testing.T) {
	s := &Service{}
	generation := s.SpeechSystemGeneration()
	if generation == "" {
		t.Fatal("missing generation for the local tavern")
	}
	heard := false
	start := func(language, text string) func(context.Context) error {
		if language != "en-US" || text != "hello" {
			t.Fatal("unexpected segment")
		}
		return func(ctx context.Context) error {
			// A native wait must not hold the service lock.
			s.Disconnect()
			heard = true
			return nil
		}
	}
	if err := s.readSystem(t.Context(), generation, "en-US", "hello", start); err != nil || !heard {
		t.Fatalf("offline playback failed: %v", err)
	}
	if err := s.readSystem(t.Context(), generation, "en-US", "stale", start); !errors.Is(err, dsh.ErrSpeechChanged) {
		t.Fatalf("stale segment: %v", err)
	}
}

func TestSystemSpeechAdmission(t *testing.T) {
	s := &Service{}
	generation := s.SpeechSystemGeneration()
	unexpected := func(string, string) func(context.Context) error {
		t.Fatal("invalid segment reached native playback")
		return nil
	}
	for _, invalid := range []struct{ language, text string }{
		{"zh-CN\x00", "hello"}, {"zh-CN", "hello\x00world"}, {"en-US", strings.Repeat("x", 16385)},
	} {
		if err := s.readSystem(t.Context(), generation, invalid.language, invalid.text, unexpected); err == nil {
			t.Fatal("invalid segment was accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.readSystem(ctx, generation, "zh-CN", "已取消", unexpected); !errors.Is(err, context.Canceled) {
		t.Fatalf("already canceled: %v", err)
	}
	missing := func(string, string) func(context.Context) error { return nil }
	if err := s.readSystem(t.Context(), generation, "en-US", "hello", missing); err == nil || err.Error() != "speech/system-unavailable" {
		t.Fatalf("missing voice: %v", err)
	}
}

func TestSystemSpeechCancellation(t *testing.T) {
	s := &Service{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	start := func(string, string) func(context.Context) error {
		return func(wait context.Context) error {
			cancel()
			return wait.Err()
		}
	}
	if err := s.readSystem(ctx, s.SpeechSystemGeneration(), "ja-JP", "こんにちは", start); !errors.Is(err, context.Canceled) {
		t.Fatalf("caller cancellation did not reach the native wait: %v", err)
	}
}
