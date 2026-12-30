package desktop

import (
	"net/http"
	"slices"
	"testing"
)

func TestSpeechCallControl(t *testing.T) {
	const first = "caa01bc5cbc14ca39cdea6a838d879a4"
	const second = "ad3ff7d141184ebbb290e6d608a1acee"
	var commands, events []string
	s := New(func(name string, data any) {
		if name == "voice:call" {
			events = append(events, data.(string))
		}
	})
	defer s.ServiceShutdown()
	host := func(http.ResponseWriter, *http.Request) { t.Error("unexpected Host request") }
	old := promptHost(t, s, host)
	s.voice.post = func(message string) { commands = append(commands, message) }
	for _, message := range []string{
		"unknown:" + first, "foreground:short", "start:" + first + ":1",
		"listen:" + first + ":1", "stop:", "start:" + first[:31] + "\x00", "start:A" + first[1:],
	} {
		if s.SpeechCallControl(old, message) == nil {
			t.Fatal("accepted malformed or stale call command")
		}
	}
	if len(commands) != 0 {
		t.Fatal("invalid command reached microphone")
	}
	for _, message := range []string{"foreground:" + first, "listen:" + first + ":1", "ack:" + first + ":1", "idle:" + first + ":2", "confirm:" + first + ":2"} {
		if err := s.SpeechCallControl(old, message); err != nil {
			t.Fatal(err)
		}
	}
	s.onVoiceEvent("ready:" + first)
	if s.SpeechCallControl(old, "start:"+second) == nil {
		t.Fatal("overlapping call accepted")
	}
	for _, interval := range []string{"not-a-number", "0", "9223372036854775808"} {
		if s.SpeechCallControl(old, "ack:"+first+":"+interval) == nil {
			t.Fatal("accepted interval outside the native range")
		}
	}
	current := promptHost(t, s, host)
	if commands[len(commands)-1] != "stop:"+first || s.SpeechCallControl(old, "start:"+first) != errDisconnected {
		t.Fatal("replaced Host still controls the microphone")
	}
	if err := s.SpeechCallControl(current, "start:"+second); err != nil {
		t.Fatal(err)
	}
	s.onVoiceEvent("pcm:" + first + ":1:stale")
	s.onVoiceEvent("cancel:" + first)
	s.onVoiceEvent("ready:" + second)
	if err := s.SpeechCallControl(current, "stop:"+first); err != errDisconnected {
		t.Fatal("old call stopped new microphone")
	}
	s.onVoiceEvent("cancel:" + second)
	s.onVoiceEvent("pcm:" + second + ":2:stale")
	if !slices.Equal(events, []string{"ready:" + first, "ready:" + second, "cancel:" + second}) || s.voice.id != "" {
		t.Fatal("stale frame, wrong owner, or missing cancellation")
	}
	if err := s.SpeechCallControl(current, "foreground:"+first); err != nil {
		t.Fatal(err)
	}
	s.onVoiceEvent("denied:" + first)
	if s.voice.id != "" {
		t.Fatal("denied microphone was not released")
	}
}
