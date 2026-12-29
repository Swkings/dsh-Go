package desktop

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/gateway"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/Swkings/dsh-Go/internal/remote"
	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"
)

// Serialize native actions, but allow closing the window to revoke a
// request during a network read. Service.mu guards active and cancel.
type petAskState struct {
	op       sync.Mutex
	active   *petOffer
	preview  *petPreview
	computer *petComputer
	cancel   context.CancelFunc
}

type petOffer struct {
	key, host, id string
	pending       *mobile.PetPending
	generation    uint64
	scope         *chatScope
	requestID     string
	content       [32]byte
	computers     []string
	speech        *petSpeech
}

// Titles and user-defined host labels may contain private prompts. Use
// identifiers on the floating overlay, never the login URL.
func petShortID(id string) string {
	if parsed, err := uuid.Parse(id); err == nil {
		return "#" + parsed.String()[:8]
	}
	sum := sha256.Sum256([]byte(id))
	return fmt.Sprintf("#%x", sum[:4])
}

func (s *Service) petHostLocked(c *dsh.Client) string {
	switch link := s.tunnel.(type) {
	case *gateway.Session:
		return "DSH " + petShortID(link.ComputerID)
	case *remote.Session:
		return "Remote " + petShortID(link.HostID)
	case *ssh.Client:
		return "SSH · " + link.RemoteAddr().String()
	default:
		return c.SpeechHost()
	}
}

func (o *petOffer) reply(issue string) mobile.PetAskReply {
	r := mobile.PetAskReply{Offer: o.key, Host: o.host, New: o.id == "", Pending: o.pending, Issue: issue}
	r.Dictation = o.speech != nil && o.pending == nil
	if !r.New {
		r.Title = petShortID(o.id)
	}
	return r
}

func (s *Service) petCurrentLocked(o *petOffer) bool {
	if s.petAsks.active != o || s.connectionGeneration != o.generation {
		return false
	}
	if o.dictating() && !o.speech.current(s.streams["chat"]) {
		return false
	}
	if o.scope == nil {
		return true
	}
	st := s.streams["chat"]
	return st != nil && st.chat == o.scope && o.scope.ctx.Err() == nil
}

func (s *Service) petAsk(ctx context.Context, req mobile.PetAskRequest) mobile.PetAskReply {
	state := &s.petAsks
	switch req.Action {
	case "preview", "dismissPreview", "openPreview":
		return s.readPetPreview(ctx, req)
	case "close":
		s.mu.Lock()
		if state.active != nil && state.active.key == req.Offer {
			state.active = nil
			if state.cancel != nil {
				state.cancel()
			}
		}
		s.mu.Unlock()
		return mobile.PetAskReply{}
	}
	if !state.op.TryLock() {
		return mobile.PetAskReply{Issue: "busy"}
	}
	defer state.op.Unlock()
	if req.Action == "appendSpeech" {
		return s.approvePetSpeech(ctx, req.Offer)
	}
	if req.Action == "computers" || req.Action == "chooseComputer" {
		return s.petComputers(ctx, req)
	}
	s.mu.Lock()
	c, err := s.activeLocked()
	if err != nil {
		state.active = nil
		s.mu.Unlock()
		return mobile.PetAskReply{Issue: "offline"}
	}
	o := state.active
	switch req.Action {
	case "current", "new":
		state.computer = nil
		state.clearPreview()
		o = &petOffer{key: rand.Text(), host: s.petHostLocked(c), generation: s.connectionGeneration}
		if st := s.streams["chat"]; req.Action == "current" && st != nil && st.chat != nil && st.chat.ctx.Err() == nil {
			o.scope, o.id = st.chat, st.chat.id
		}
		if s.draftScope.owner == "mobile" {
			o.speech = &petSpeech{origin: petChat(s.streams["chat"])}
		}
		state.active = o
	case "speech", "transcribe":
		if o == nil || o.key != req.Offer || o.speech == nil || o.pending != nil ||
			!o.speech.accept(req.Action) || !s.petCurrentLocked(o) {
			s.mu.Unlock()
			return mobile.PetAskReply{Issue: "stale"}
		}
	case "send", "respond":
		if o == nil || req.Offer != o.key || o.dictating() || !s.petCurrentLocked(o) {
			s.mu.Unlock()
			return mobile.PetAskReply{Issue: "stale"}
		}
	default:
		s.mu.Unlock()
		return mobile.PetAskReply{Issue: "invalid"}
	}
	ctx, cancel := context.WithCancel(ctx)
	state.cancel = cancel
	s.mu.Unlock()
	defer cancel()
	scope := o.scope
	if o.dictating() {
		scope = o.speech.origin
	}
	if scope != nil {
		var release context.CancelFunc
		ctx, release = commandContext(ctx, scope)
		defer release()
	}
	reply := s.petAction(ctx, c, o, req)
	s.mu.Lock()
	defer s.mu.Unlock()
	state.cancel = nil
	if !s.petCurrentLocked(o) || ctx.Err() != nil {
		return mobile.PetAskReply{Issue: "stale"}
	}
	if reply.Issue == "stale" || reply.Issue == "" && (req.Action == "send" || req.Action == "respond") ||
		o.dictating() && reply.Issue != "" {
		state.active = nil
	}
	if reply.Issue == "" && req.Action == "send" {
		reply.Preview = rand.Text()
		state.preview = &petPreview{key: reply.Preview, id: o.id, requestID: o.requestID}
	}
	return reply
}

func (s *Service) petAction(ctx context.Context, c *dsh.Client, o *petOffer, req mobile.PetAskRequest) mobile.PetAskReply {
	if o.dictating() {
		return o.speech.handle(ctx, c, req)
	}
	if req.Action == "new" || req.Action == "current" && o.scope == nil {
		return o.reply("")
	}
	if req.Action == "respond" {
		return o.respond(ctx, c, req)
	}
	text := strings.TrimSpace(req.Text)
	if req.Action == "send" {
		if o.pending != nil {
			return o.reply("busy")
		}
		size := 0
		for _, r := range req.Text {
			size += utf16.RuneLen(r)
		}
		if text == "" || size > 4000 {
			return o.reply("invalid")
		}
		if o.scope != nil {
			if !o.scope.write.TryLock() {
				return o.reply("busy")
			}
			defer o.scope.write.Unlock()
		}
		if o.id == "" {
			id, err := c.Create(ctx, "", "")
			if err != nil {
				return o.reply("failed")
			}
			// A failed read or prompt must not create another empty chat.
			o.id = id
		}
	}
	rows, err := c.Sessions(ctx)
	if err != nil {
		return o.reply("failed")
	}
	var session dsh.Session
	for _, row := range rows {
		if row.SessionID == o.id {
			session = row
			break
		}
	}
	pending := c.PetPending(o.id)
	running := session.Running || o.scope != nil && o.scope.running.Load()
	if req.Action == "current" {
		if !session.CanPetAsk() || running && pending == nil {
			o.scope, o.id = nil, ""
			return o.reply("")
		}
		o.pending = (*mobile.PetPending)(pending)
		return o.reply("")
	}
	s.mu.Lock()
	current := s.petCurrentLocked(o)
	s.mu.Unlock()
	if !current {
		return mobile.PetAskReply{Issue: "stale"}
	}
	if !session.CanPetAsk() {
		if o.scope == nil { // The newly created chat may not yet be live.
			return o.reply("failed")
		}
		return mobile.PetAskReply{Issue: "stale"}
	}
	if running || pending != nil {
		o.pending = (*mobile.PetPending)(pending)
		return o.reply("busy")
	}
	// A manual retry of the same unsettled prompt reuses its receipt key;
	// storing a digest avoids retaining the user's draft in the service.
	digest := sha256.Sum256([]byte(text))
	if o.requestID == "" || o.content != digest {
		o.requestID, o.content = uuid.NewString(), digest
	}
	if err := c.Prompt(ctx, o.id, text, o.requestID); err != nil {
		return o.reply("failed")
	}
	return mobile.PetAskReply{}
}

func (o *petOffer) respond(ctx context.Context, c *dsh.Client, req mobile.PetAskRequest) mobile.PetAskReply {
	if o.pending == nil || req.EventID == "" || req.EventID != o.pending.EventID {
		return mobile.PetAskReply{Issue: "stale"}
	}
	// A foreground-only offer cannot become actionable when more details
	// arrive. The user must see a fresh prompt before deciding.
	if o.pending.Kind == "open" {
		return o.reply("invalid")
	}
	err := c.PetRespond(ctx, o.id, req.EventID, req.Decision, req.Index)
	if err == nil {
		return mobile.PetAskReply{}
	}
	switch err.Error() {
	case "dsh/request-not-pending":
		return mobile.PetAskReply{Issue: "stale"}
	case "dsh/invalid-decision":
		return o.reply("invalid")
	}
	return o.reply("failed")
}
