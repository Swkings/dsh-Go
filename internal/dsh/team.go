package dsh

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

type TeamBoard struct {
	RootID  string       `json:"rootId"`
	Seq     int64        `json:"seq"`
	Enabled *bool        `json:"enabled"`
	Members []TeamMember `json:"members"`
	Tasks   []TeamTask   `json:"tasks"`
	Failure string       `json:"failure"`
}

type TeamMember struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Phase string `json:"phase"`
	Error string `json:"error"`
}

type TeamTask struct {
	ID          string   `json:"id"`
	Subject     string   `json:"subject"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	OwnerID     string   `json:"ownerId"`
	OwnerName   string   `json:"ownerName"`
	Ready       bool     `json:"ready"`
	BlockedBy   []string `json:"blockedBy"`
	WriteScopes []string `json:"writeScopes"`
	Warnings    []string `json:"writeScopeWarnings"`
}

type teamState struct {
	root    string
	seq     int64
	team    object
	catalog []any
}

func (s *teamState) replace(projection object) {
	s.seq = -1
	if seq, ok := integer(projection["asOfSeq"]); ok {
		s.seq = seq
	}
	values := obj(projection["values"])
	s.team = obj(values["agentTeam"])
	s.catalog = list(values["subagentCatalog"])
}

func (s *teamState) apply(frame object) bool {
	if frame["type"] == "baseline" {
		// A fresh generation can carry an earlier sequence, or no resident
		// projection at all for an inactive root.
		s.replace(obj(obj(obj(frame["value"])["projections"])[s.root]))
		return true
	}
	seq, ok := integer(frame["seq"])
	if frame["sessionId"] != s.root || !ok || seq <= s.seq {
		return false
	}
	changed := false
	update := func(key string, value any) {
		switch key {
		case "agentTeam":
			s.team = obj(value)
		case "subagentCatalog":
			s.catalog = list(value)
		default:
			return
		}
		changed = true
	}
	if changes, ok := frame["changes"].([]any); ok {
		for _, item := range changes {
			row := obj(item)
			update(str(row["key"]), row["val"])
		}
	} else {
		update(str(frame["key"]), frame["value"])
	}
	if changed {
		s.seq = seq
	}
	return changed
}

func (s *teamState) board(c *Client) (*TeamBoard, error) {
	if s.team == nil {
		return nil, nil
	}
	raw, err := json.Marshal(s.team)
	if err != nil {
		return nil, errProtocol
	}
	var board TeamBoard
	if json.Unmarshal(raw, &board) != nil {
		return nil, errProtocol
	}
	board.RootID, board.Seq = s.root, s.seq
	board.Tasks = slices.DeleteFunc(board.Tasks, func(task TeamTask) bool { return task.ID == "" || task.Status == "deleted" })
	board.Members = slices.DeleteFunc(board.Members, func(member TeamMember) bool { return member.ID == "" })
	// In 0.3 the roster moved to subagentCatalog. Historical explicit
	// rosters own their lifecycle fields, including failed provisioning.
	if len(board.Members) == 0 && board.Enabled != nil && *board.Enabled {
		board.Members = append(board.Members, TeamMember{ID: s.root, Name: "lead", Phase: "active"})
		seen := map[string]bool{s.root: true}
		for _, item := range s.catalog {
			entry := obj(item)
			id := str(entry["id"])
			if id == "" || entry["mode"] != "continuable" || seen[id] {
				continue
			}
			seen[id] = true
			name := cmp.Or(strings.TrimSpace(str(entry["name"])), strings.TrimSpace(str(entry["label"])), id)
			board.Members = append(board.Members, TeamMember{ID: id, Name: name, Phase: "active"})
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.routes == nil {
		c.routes = map[string]subagent{}
	}
	for _, member := range board.Members {
		if member.ID != s.root && c.routes[member.ID].parent == "" {
			c.routes[member.ID] = subagent{s.root, "continuable"}
		}
	}
	return &board, nil
}

func (c *Client) readTeam(ctx context.Context, state *teamState) error {
	const method = "session/projections"
	value, err := c.Call(ctx, method, object{"request": object{"sessionId": state.root}})
	if EndpointAbsent(err, method) {
		state.replace(nil)
		return nil
	}
	if err != nil {
		return err
	}
	state.replace(obj(value))
	return nil
}

func (c *Client) TeamBoard(ctx context.Context, root string) (*TeamBoard, error) {
	state := teamState{root: root}
	if err := c.readTeam(ctx, &state); err != nil {
		return nil, err
	}
	return state.board(c)
}

func (c *Client) SetTeamEnabled(ctx context.Context, root string, enabled bool) error {
	const method = "agentTeams/setEnabled"
	_, err := c.Call(ctx, method, object{"agentId": root, "enabled": enabled})
	if EndpointAbsent(err, method) {
		return errors.New("agentTeams/unavailable")
	}
	return err
}

func (c *Client) WatchTeam(ctx context.Context, root string, emit func(*TeamBoard)) error {
	ctx, cancel := c.scoped(ctx)
	defer cancel()
	for {
		state := teamState{root: root, seq: -1}
		received := false
		err := c.stream(ctx, "session/control", nil, nil, "", func(item delivery) error {
			frame := obj(item.item)
			if !state.apply(frame) {
				return nil
			}
			if frame["type"] == "baseline" && state.team == nil {
				if err := c.readTeam(ctx, &state); err != nil {
					return err
				}
			}
			board, err := state.board(c)
			if err != nil {
				return err
			}
			received = true
			emit(board)
			return nil
		})
		if !received || !errors.Is(err, errDisconnected) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
