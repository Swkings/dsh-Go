package desktop

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/google/uuid"
)

func recordingService(t *testing.T, recorder Recorder, host http.HandlerFunc) (*Service, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-test", Value: "fixture"})
			http.Redirect(w, r, "/test", http.StatusSeeOther)
			return
		}
		if host == nil {
			t.Error("recording reached Host before transcription")
			return
		}
		host(w, r)
	}))
	t.Cleanup(server.Close)
	s := NewWithPlatform(nil, nil, Platform{Recorder: recorder})
	t.Cleanup(func() { s.ServiceShutdown() })
	if _, err := s.Connect(t.Context(), server.URL+"/?token=fixture"); err != nil {
		t.Fatal(err)
	}
	_, generation, err := s.clientConnection()
	if err != nil {
		t.Fatal(err)
	}
	return s, generation
}

func TestSpeechRecordingControls(t *testing.T) {
	ctx, id := t.Context(), uuid.NewString()
	noNative := NewWithPlatform(nil, nil, Platform{})
	if _, err := noNative.SpeechRecording(ctx, "1", id, "start", 1); err == nil || err.Error() != "speech/unavailable" {
		t.Fatal("platform without recorder accepted capture")
	}
	if text, err := noNative.SpeechTranscribeRecording(ctx, "1", "test", "host-local", "zh", id); text != "" || err == nil || err.Error() != "speech/unavailable" {
		t.Fatal("platform without recorder accepted take")
	}

	var calls []string
	s, g := recordingService(t, func(ctx context.Context, action, key string, seconds int) (int, string, error) {
		calls = append(calls, fmt.Sprintf("%s %s %d", action, key, seconds))
		return 9644, "private native payload", nil
	}, nil)
	for _, tc := range []struct {
		action, id string
		seconds    int
	}{
		{"start", id, 0}, {"start", id, 601}, {"cancel", id, 1}, {"stop", id, -1}, {"take", id, 0}, {"other", id, 0},
		{"start", "", 1}, {"stop", "1:" + id, 0}, {"cancel", "bad", 0},
	} {
		if n, err := s.SpeechRecording(ctx, g, tc.id, tc.action, tc.seconds); n != 0 || err == nil || err.Error() != "speech/rejected" {
			t.Error("invalid control accepted", tc.action)
		}
	}
	for _, seconds := range []int{1, 600} {
		if _, err := s.SpeechRecording(ctx, g, id, "start", seconds); err != nil {
			t.Fatal(err)
		}
		if n, err := s.SpeechRecording(ctx, g, id, "stop", 0); err != nil || n != 9644 {
			t.Fatal("incorrect recording length")
		}
	}
	s.Disconnect()
	if _, err := s.SpeechRecording(ctx, g, id, "start", 1); !errors.Is(err, dsh.ErrSpeechChanged) {
		t.Fatal("stale start accepted")
	}
	if _, err := s.SpeechRecording(ctx, g, id, "cancel", 0); err != nil {
		t.Fatal(err)
	}
	key := g + ":" + id
	if !slices.Equal(calls, []string{"start " + key + " 1", "stop " + key + " 0", "start " + key + " 600", "stop " + key + " 0", "cancel " + key + " 0"}) {
		t.Fatal("incorrect native dispatch")
	}
}

func TestSpeechRecordingDisconnectBeforeConfirmation(t *testing.T) {
	for _, action := range []string{"stop", "take"} {
		t.Run(action, func(t *testing.T) {
			ctx, id := t.Context(), uuid.NewString()
			var calls []string
			s, g := recordingService(t, func(_ context.Context, op, key string, seconds int) (int, string, error) {
				calls = append(calls, op+" "+key)
				return 0, "", nil
			}, nil)
			key := g + ":" + id
			want := []string{"start " + key}
			if _, err := s.SpeechRecording(ctx, g, id, "start", 60); err != nil {
				t.Fatal(err)
			}
			if action == "take" {
				if _, err := s.SpeechRecording(ctx, g, id, "stop", 0); err != nil {
					t.Fatal(err)
				}
				want = append(want, "stop "+key)
			}
			s.Disconnect()
			var err error
			if action == "stop" {
				_, err = s.SpeechRecording(ctx, g, id, "stop", 0)
			} else {
				var text string
				text, err = s.SpeechTranscribeRecording(ctx, g, "test", "host-local", "zh", id)
				if text != "" {
					t.Fatal("stale audio escaped")
				}
			}
			if !errors.Is(err, dsh.ErrSpeechChanged) || !slices.Equal(calls, append(want, "cancel "+key)) {
				t.Fatal("expired request must release only the previous recording")
			}
		})
	}
}

func TestSpeechRecordingLateResult(t *testing.T) {
	for _, action := range []string{"start", "stop", "take"} {
		t.Run(action, func(t *testing.T) {
			var s *Service
			var generation string
			id := uuid.NewString()
			var calls []string
			s, generation = recordingService(t, func(ctx context.Context, op, key string, seconds int) (int, string, error) {
				if key != generation+":"+id {
					t.Fatal("wrong owner")
				}
				calls = append(calls, op)
				if op != "cancel" {
					s.Disconnect()
				}
				return 9644, "private native payload", nil
			}, nil)
			var err error
			want := []string{action}
			if action == "take" {
				var text string
				text, err = s.SpeechTranscribeRecording(t.Context(), generation, "test", "host-local", "zh", id)
				if text != "" {
					t.Fatal("stale text escaped")
				}
			} else {
				want = append(want, "cancel")
				seconds := 0
				if action == "start" {
					seconds = 1
				}
				_, err = s.SpeechRecording(t.Context(), generation, id, action, seconds)
			}
			if !errors.Is(err, dsh.ErrSpeechChanged) || !slices.Equal(calls, want) {
				t.Fatal("late native result survived disconnect")
			}
		})
	}
}

func TestSpeechRecordingErrors(t *testing.T) {
	var nativeErr error
	s, g := recordingService(t, func(context.Context, string, string, int) (int, string, error) {
		return 9644, "private", nativeErr
	}, nil)
	for _, tc := range []struct {
		err  error
		code string
	}{
		{errors.New("speech/permission-denied"), "speech/permission-denied"},
		{errors.New("speech/interrupted"), "speech/interrupted"},
		{fmt.Errorf("private: %w", context.Canceled), "speech/interrupted"},
		{fmt.Errorf("private: %w", dsh.ErrSpeechChanged), "speech/target-changed"},
		{errors.New("private"), "speech/request-failed"},
	} {
		nativeErr = tc.err
		id := uuid.NewString()
		if n, err := s.SpeechRecording(t.Context(), g, id, "start", 1); n != 0 || err == nil || err.Error() != tc.code {
			t.Fatal("unsafe control error")
		}
		if text, err := s.SpeechTranscribeRecording(t.Context(), g, "test", "host-local", "zh", id); text != "" || err == nil || err.Error() != tc.code {
			t.Fatal("unsafe take error")
		}
	}
}

// The same zero-filled protocol boundary as internal/dsh/speech_test.go.
func silentWave() []byte {
	data := make([]byte, 44+9600)
	copy(data, "RIFF")
	copy(data[8:], "WAVEfmt ")
	copy(data[36:], "data")
	for offset, field := range map[int]int{4: len(data) - 8, 16: 16, 24: 16000, 28: 32000, 40: len(data) - 44} {
		binary.LittleEndian.PutUint32(data[offset:], uint32(field))
	}
	for offset, field := range map[int]int{20: 1, 22: 1, 32: 2, 34: 16} {
		binary.LittleEndian.PutUint16(data[offset:], uint16(field))
	}
	return data
}

func TestSpeechRecordingTranscribe(t *testing.T) {
	ctx, id := t.Context(), uuid.NewString()
	wav := base64.StdEncoding.EncodeToString(silentWave())
	var uploads atomic.Int32
	host := func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID      string `json:"rpcId"`
			Payload struct {
				Args struct {
					Request struct{ AudioBase64, ProviderID, Language string }
				}
			}
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("bad RPC")
			return
		}
		var value any
		switch r.URL.Path {
		case "/api/speech/catalog":
			value = map[string]any{
				"providers": []any{map[string]string{"id": "test", "location": "host-local"}},
				"selection": map[string]string{"providerId": "test", "language": "zh"},
			}
		case "/api/speech/transcribe":
			uploads.Add(1)
			input := req.Payload.Args.Request
			if input.AudioBase64 != wav || input.ProviderID != "test" || input.Language != "zh" {
				t.Error("wrong audio or route")
			}
			value = map[string]string{"text": " draft "}
		default:
			t.Error("unexpected endpoint")
		}
		json.NewEncoder(w).Encode(map[string]any{"type": "server-response", "rpcId": req.ID, "result": map[string]any{"ok": true, "value": value}})
	}
	var takes int
	var s *Service
	var generation string
	s, generation = recordingService(t, func(_ context.Context, op, key string, seconds int) (int, string, error) {
		if op != "take" || key != generation+":"+id || seconds != 0 {
			t.Fatal("incorrect take")
		}
		takes++
		return 9644, wav, nil
	}, host)
	if text, err := s.SpeechTranscribeRecording(ctx, generation, "test", "cloud", "zh", id); text != "" || !errors.Is(err, dsh.ErrSpeechChanged) || uploads.Load() != 0 {
		t.Fatal("location drift accepted")
	}
	if text, err := s.SpeechTranscribeRecording(ctx, generation, "test", "host-local", "zh", id); text != "draft" || err != nil || uploads.Load() != 1 || takes != 2 {
		t.Fatal("incorrect transcription or duplicate upload")
	}
}
