package desktop

import (
	"context"
	"errors"
	"strconv"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

type stream struct {
	ctx      context.Context
	cancel   context.CancelFunc
	inputs   chan any
	chat     *chatScope
	recovery *recoveryScope
}

func (s *Service) subscribe(key string, duplex bool, run func(*dsh.Client, *stream) error, finish func(error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.subscribeLocked(key, duplex, run, finish)
}

func (s *Service) subscribeLocked(key string, duplex bool, run func(*dsh.Client, *stream) error, finish func(error)) error {
	c, err := s.activeLocked()
	if err != nil {
		return err
	}
	if old := s.streams[key]; old != nil {
		old.cancel()
	}
	// The Wails call ends when a subscription is accepted. Its stream lives
	// until detach, a host switch or a terminal frame.
	ctx, cancel := context.WithCancel(context.Background())
	st := &stream{ctx: ctx, cancel: cancel}
	if duplex {
		st.inputs = make(chan any)
	}
	s.streams[key] = st
	go func() {
		defer cancel()
		err := run(c, st)
		s.mu.Lock()
		if s.streams[key] == st {
			delete(s.streams, key)
		}
		s.mu.Unlock()
		if ctx.Err() == nil {
			finish(err)
		}
	}()
	return nil
}

func (s *Service) detach(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.detachLocked(key)
}

func (s *Service) detachLocked(key string) {
	if st := s.streams[key]; st != nil {
		delete(s.streams, key)
		st.cancel()
	}
}

// Session IDs may repeat across Hosts. A delayed call must not replace
// the new chat stream between checking the generation and subscribing.
func (s *Service) Watch(id string, cursor int64, connection string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if connection != strconv.FormatUint(s.connectionGeneration, 10) {
		return errDisconnected
	}
	return s.subscribeLocked("chat", false, func(c *dsh.Client, st *stream) error {
		return c.WatchFrom(st.ctx, id, cursor, func(e dsh.Event) {
			if st.ctx.Err() == nil {
				e.Scope = s.updateChatScope(st, id, e.Type, e.ArtifactBase)
				if (e.Type == "todos" || e.Type == "status" || e.Type == "pulse") && st.chat != nil {
					e.Scope = st.chat.key
				}
				if (e.Type == "snapshot" || e.Type == "status") && st.chat != nil {
					st.chat.running.Store(e.Running)
				}
				if e.Type == "snapshot" || e.OwnForkPrompt != nil {
					s.observeReply(st, e.OwnForkPrompt)
					if e.Type == "fork-prompt" || st.ctx.Err() != nil {
						return
					}
				}
				s.emit("chat", e)
				if e.Type == "snapshot" && e.Scope != "" {
					s.watchPanels(c, id, e.Scope)
				}
			}
		})
	}, func(err error) {
		if err != nil {
			s.emit("chat", dsh.Event{SessionID: id, Type: "disconnected", Text: err.Error()})
		}
	})
}

func (s *Service) Unwatch(connection string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.activeLocked(); err == nil && connection == strconv.FormatUint(s.connectionGeneration, 10) {
		s.detachLocked("chat")
	}
}

func (s *Service) Subscribe(id, method string, args map[string]any) error {
	if method == "team" {
		return s.watchTeam(id, args)
	}
	switch method {
	case "skills":
		if session, _ := args["sessionId"].(string); session == "" {
			return errors.New("skills/unavailable")
		}
	case "chatUI", "chatStarters", "hostTerminal/follow", "hostTerminal/retain":
	case "cordis", "plugins", "sessions", "goal", "terminal/attach", "terminal/retain", "job/list", "job/follow", "workspace/follow", "workspaceFiles/changes", "mcpManager/watch":
	default:
		return errors.New("dsh/unsupported-stream")
	}
	key := "tool:" + id
	return s.subscribe(key, method == "terminal/attach" || method == "hostTerminal/follow", func(c *dsh.Client, st *stream) error {
		emit := func(data any) {
			if st.ctx.Err() == nil {
				s.emit(key, map[string]any{"value": data})
			}
		}
		if method == "chatStarters" || method == "cordis" || method == "plugins" || method == "skills" || method == "hostTerminal/follow" || method == "hostTerminal/retain" {
			connection, _ := args["connection"].(string)
			if c != s.clientForConnection(connection) {
				return errDisconnected
			}
			if method == "chatStarters" {
				return c.WatchChatStarters(st.ctx, emit)
			}
			if method == "hostTerminal/follow" || method == "hostTerminal/retain" {
				terminalID, _ := args["id"].(string)
				return c.WatchHostTerminal(st.ctx, terminalID, st.inputs, emit)
			}
			if method == "skills" {
				return c.WatchSkills(st.ctx, args["sessionId"].(string), emit)
			}
			watch := c.WatchHostPlugins
			if method == "cordis" {
				watch = c.WatchCordis
			}
			return watch(st.ctx, func() { emit(true) })
		}
		if method == "chatUI" {
			session, _ := args["sessionId"].(string)
			scope, _ := args["scope"].(string)
			owner, target, err := s.chatTarget(session)
			if err != nil || owner != c || scope != target.key {
				return errDisconnected
			}
			ctx, cancel := commandContext(st.ctx, target)
			defer cancel()
			return c.WatchChatUI(ctx, session, func(value any) {
				if target.ctx.Err() == nil {
					emit(value)
				}
			})
		}
		if method == "sessions" {
			return c.WatchSessions(st.ctx, func(e dsh.Event) { emit(e) })
		}
		if method == "mcpManager/watch" {
			return c.WatchMCP(st.ctx, emit)
		}
		if method == "workspace/follow" {
			return c.WatchWorkspaces(st.ctx, emit)
		}
		if method == "goal" {
			agent, _ := args["agentId"].(string)
			ctx := st.ctx
			if scope, scoped := args["scope"]; scoped {
				var cancel context.CancelFunc
				var err error
				ctx, cancel, err = s.goalContext(ctx, c, agent, scope)
				if err != nil {
					return err
				}
				defer cancel()
			}
			return c.WatchGoal(ctx, agent, func() {
				if ctx.Err() == nil {
					emit(true)
				}
			})
		}
		return c.Duplex(st.ctx, method, args, st.inputs, emit)
	}, func(err error) {
		frame := map[string]any{"done": true}
		if err != nil {
			frame["error"] = err.Error()
		}
		s.emit(key, frame)
	})
}

func (s *Service) Unsubscribe(id string) { s.detach("tool:" + id) }

func (s *Service) TerminalInput(ctx context.Context, id string, command map[string]any) error {
	s.mu.Lock()
	st := s.streams["tool:"+id]
	s.mu.Unlock()
	if st == nil || st.inputs == nil {
		return errors.New("terminal/detached")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-st.ctx.Done():
		return errors.New("terminal/detached")
	case st.inputs <- command:
		return nil
	}
}
