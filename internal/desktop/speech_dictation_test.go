package desktop

import (
	"context"
	"errors"
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/google/uuid"
)

func TestSpeechDictationLocalGeneration(t *testing.T) {
	id := uuid.NewString()
	var seen []string
	s := &Service{emit: func(name string, value any) {
		if name != "dictation:"+id {
			t.Fatal("wrong event scope")
		}
		seen = append(seen, value.(string))
	}}
	gen := s.SpeechSystemGeneration()
	run := func(action, key, language string) func(context.Context, func(string)) (string, error) {
		if action != "device" || key != gen+":"+id || language != "zh-CN" {
			t.Fatal("unexpected native request")
		}
		return func(ctx context.Context, partial func(string)) (string, error) {
			partial("")
			partial("正在听")
			return "已完成", nil
		}
	}
	text, err := s.dictate(t.Context(), gen, id, "device", "zh-CN", run)
	if err != nil || text != "已完成" || len(seen) != 2 || seen[1] != "正在听" {
		t.Fatal("offline dictation did not deliver started, partial and final results")
	}
	stale := func(action, key, language string) func(context.Context, func(string)) (string, error) {
		return func(ctx context.Context, partial func(string)) (string, error) {
			s.Disconnect()
			partial("stale")
			return "stale", nil
		}
	}
	text, err = s.dictate(t.Context(), gen, id, "apple", "en-US", stale)
	if !errors.Is(err, dsh.ErrSpeechChanged) || text != "" || len(seen) != 2 {
		t.Fatal("stale text leaked after a host change")
	}
}

func TestSpeechDictationRejectsStaleOrInvalidInput(t *testing.T) {
	s := &Service{}
	id := uuid.NewString()
	gen := s.SpeechSystemGeneration()
	unexpected := func(string, string, string) func(context.Context, func(string)) (string, error) {
		t.Fatal("invalid request reached native dictation")
		return nil
	}
	for _, item := range []struct{ generation, id, action, language string }{
		{"other", id, "device", "en-US"}, {gen, "", "probe", "zh-CN"}, {gen, id, "reset", "ja-JP"},
		{gen, id, "cancel", "zh-CN"}, {gen, id, "apple", "ja\x00JP"}, {gen, id, "finish", ""},
	} {
		if value, err := s.dictate(t.Context(), item.generation, item.id, item.action, item.language, unexpected); err == nil || value != "" {
			t.Fatal("invalid control accepted")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if text, err := s.dictate(ctx, gen, id, "apple", "es-ES", unexpected); text != "" || err == nil {
		t.Fatal("accepted cancelled request")
	}
}

func TestSpeechDictationPrivateFailureAndCancellation(t *testing.T) {
	s := &Service{emit: func(string, any) { t.Fatal("stale recognition event") }}
	id := uuid.NewString()
	gen := s.SpeechSystemGeneration()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	failure := func(action, key, language string) func(context.Context, func(string)) (string, error) {
		return func(ctx context.Context, partial func(string)) (string, error) {
			switch action {
			case "device":
				cancel()
				partial("discarded")
				return "discarded", nil
			case "probe":
				return "", errors.New("speech/dictation-denied")
			default:
				return "private", errors.New("private")
			}
		}
	}
	for _, item := range []struct{ action, code string }{
		{"probe", "speech/dictation-denied"}, {"apple", "speech/request-failed"}, {"device", "speech/interrupted"},
	} {
		text, err := s.dictate(ctx, gen, id, item.action, "en-US", failure)
		if text != "" || err == nil || err.Error() != item.code {
			t.Fatalf("unexpected %s failure: %v", item.action, err)
		}
	}
}
