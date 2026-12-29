package desktop

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/host"
)

func (s *Service) computer(ctx context.Context) (*host.Client, error) {
	s.localMu.Lock()
	defer s.localMu.Unlock()
	return s.computerLocked(ctx)
}

func (s *Service) computerLocked(ctx context.Context) (*host.Client, error) {
	if s.local != nil {
		if s.local.Current() {
			return s.local, nil
		}
		s.closeComputerLocked()
	}
	var err error
	s.local, err = host.Ensure(ctx)
	return s.local, err
}

func (s *Service) closeComputerLocked() {
	if s.channel != nil {
		s.channel.Close()
		s.channel = nil
	}
	if s.local != nil {
		s.local.Close()
		s.local = nil
	}
}

func (s *Service) Engine(ctx context.Context, action string) (host.DSHStatus, error) {
	c, err := s.computer(ctx)
	if err != nil {
		return host.DSHStatus{}, err
	}
	return c.DSH(ctx, action)
}

func (s *Service) Gateway(ctx context.Context, command map[string]any) (map[string]any, error) {
	c, err := s.computer(ctx)
	if err != nil {
		return nil, err
	}
	return c.Gateway(ctx, command)
}

func (s *Service) agentChannel(ctx context.Context) (*host.Channel, error) {
	s.localMu.Lock()
	defer s.localMu.Unlock()
	c, err := s.computerLocked(ctx)
	if err != nil {
		return nil, err
	}
	if s.channel == nil || !s.channel.Alive() {
		s.channel, err = c.Agents(ctx, func(data map[string]any) { s.emit("agent", data) })
	}
	return s.channel, err
}

func (s *Service) Agent(ctx context.Context, op string, args map[string]any) (map[string]any, error) {
	if op == "paired-info" || op == "paired" {
		return s.pairedAgent(ctx, op, args)
	}
	if op == "host-service" || op == "host-autostart" || op == "host-stop" {
		s.localMu.Lock()
		defer s.localMu.Unlock()
		out, err := host.ManageLocal(ctx, op, args)
		if err == nil && op == "host-stop" {
			s.closeComputerLocked()
		}
		return out, err
	}
	if op == "host-status" || op == "host-update" || op == "host-repair" {
		s.localMu.Lock()
		defer s.localMu.Unlock()
		return host.Installation(ctx, op, args)
	}
	ch, err := s.agentChannel(ctx)
	if err != nil {
		return nil, err
	}
	if op == "preview" {
		return agentPreview(ctx, ch, args)
	}
	if op == "task-output" || op == "subagent-history" {
		reply, err := ch.Call(ctx, op, args)
		if err != nil {
			return nil, err
		}
		return savedTaskDetails(op, reply)
	}
	if op == "auth-open" || op == "auth-copy" {
		return agentChallenge(ctx, ch, op, args)
	}
	return ch.Call(ctx, op, args)
}
