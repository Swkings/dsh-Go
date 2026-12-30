package desktop

import (
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
)

type speechCall struct {
	id     string
	post   func(string)
	unbind func()
}

var errCallUnavailable = errors.New("speech/call-unavailable")

func (a *speechCall) stop() {
	if a.id != "" {
		a.post("stop:" + a.id)
		a.id = ""
	}
}

// Commands and disconnects join the same queue on the iOS main actor. The
// microphone may still be waiting for permission when the Host is replaced.
func (s *Service) SpeechCallControl(generation, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := &s.voice
	if a.post == nil {
		return errCallUnavailable
	}
	if _, err := s.activeLocked(); err != nil || generation != strconv.FormatUint(s.connectionGeneration, 10) {
		return errDisconnected
	}
	op, args, _ := strings.Cut(message, ":")
	id, interval, extra := strings.Cut(args, ":")
	switch op {
	case "start", "foreground":
		if len(id) != 32 || extra || id != strings.ToLower(id) {
			return errCallUnavailable
		}
		if _, err := hex.DecodeString(id); err != nil {
			return errCallUnavailable
		}
		if a.id != "" {
			return errors.New("speech/busy")
		}
		a.id = id
	case "listen", "idle", "confirm", "ack":
		if number, err := strconv.ParseUint(interval, 10, 63); err != nil || number == 0 {
			return errCallUnavailable
		}
	case "stop", "mute", "unmute", "alive":
		if extra {
			return errCallUnavailable
		}
	default:
		return errCallUnavailable
	}
	if id == "" || a.id != id {
		return errDisconnected
	}
	if op == "stop" {
		a.id = ""
	}
	a.post(message)
	return nil
}

func (s *Service) onVoiceEvent(message string) {
	op, args, _ := strings.Cut(message, ":")
	id, _, _ := strings.Cut(args, ":")
	s.mu.Lock()
	if id == "" || id != s.voice.id {
		s.mu.Unlock()
		return
	}
	if op == "denied" || op == "cancel" {
		s.voice.id = ""
	}
	s.mu.Unlock()
	s.emit("voice:call", message)
}
