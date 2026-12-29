package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
)

// Only ConnectMobile offers dictation. Keep neither the recording nor the
// transcript here. The native foreground dialog owns both until dismissed.
type petSpeech struct {
	origin               *chatScope
	claimed, transcribed bool
	language             string
}

func (o *petOffer) dictating() bool { return o.speech != nil && o.speech.claimed }

func petChat(st *stream) *chatScope {
	if st == nil {
		return nil
	}
	return st.chat
}

func (v *petSpeech) current(st *stream) bool {
	return v.origin == petChat(st) && (v.origin == nil || v.origin.ctx.Err() == nil)
}

func (v *petSpeech) accept(action string) bool {
	switch action {
	case "speech":
		if v.claimed {
			return false
		}
		v.claimed = true
		return true
	case "transcribe":
		return v.claimed && !v.transcribed
	}
	return false
}

func (v *petSpeech) handle(ctx context.Context, c *dsh.Client, req mobile.PetAskRequest) mobile.PetAskReply {
	if req.Action == "speech" {
		cat, err := c.PetSpeechCatalog(ctx)
		if err != nil || cat == nil {
			return mobile.PetAskReply{Issue: "voice"}
		}
		// VoiceMicrophone emits 100 ms of mono PCM16 at 16 kHz per frame.
		frames := min((cat.MaxAudioBytes-44)/3200, int(min(60, cat.MaxDurationSeconds)*10))
		if frames < 3 {
			return mobile.PetAskReply{Issue: "voice"}
		}
		v.language = cat.Selection.Language
		return mobile.PetAskReply{SpeechFrames: frames}
	}
	text, err := c.PetSpeechTranscribe(ctx, v.language, req.Audio)
	if err != nil || text == "" {
		return mobile.PetAskReply{Issue: "failed"}
	}
	v.transcribed = true
	return mobile.PetAskReply{Transcript: text}
}

// The Activity calls this immediately before appending to the native draft.
// No I/O or blocking on a concurrent connection change on the UI thread.
func (s *Service) approvePetSpeech(ctx context.Context, ticket string) mobile.PetAskReply {
	if !s.mu.TryLock() {
		return mobile.PetAskReply{Issue: "busy"}
	}
	defer s.mu.Unlock()
	o := s.petAsks.active
	if o == nil || o.key != ticket || !o.dictating() || !o.speech.transcribed || !s.petCurrentLocked(o) || ctx.Err() != nil {
		return mobile.PetAskReply{Issue: "stale"}
	}
	s.petAsks.active = nil
	return mobile.PetAskReply{CanAppend: true}
}
