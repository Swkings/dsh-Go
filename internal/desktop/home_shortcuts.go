package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"runtime"
	"strconv"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

// Reuse the draft owner to distinguish identical chat IDs on different Hosts.
// UIKit retains the items across launches, so never expose the endpoint or ID.
func shortcutID(owner, id string) string {
	digest := sha256.Sum256([]byte(owner + "\x00" + id))
	return hex.EncodeToString(digest[:])
}

func (s *Service) UpdateHomeShortcuts(connection string, items []mobile.HomeShortcut) error {
	limit := 2
	if runtime.GOOS == "android" {
		limit = 3
	}
	return s.publishShortcuts(connection, items, limit, mobile.PublishShortcuts)
}

func (s *Service) publishShortcuts(connection string, items []mobile.HomeShortcut, limit int, publish func([]mobile.HomeShortcut) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.activeLocked(); err != nil || connection != strconv.FormatUint(s.connectionGeneration, 10) {
		return errDisconnected
	}
	// Temporary pairings have no persistent identity and must leave no titles.
	recent := make([]mobile.HomeShortcut, 0, limit)
	if owner := s.draftScope.owner; owner != "" {
		for _, item := range items[:min(limit, len(items))] {
			recent = append(recent, mobile.HomeShortcut{ID: shortcutID(owner, item.ID), Title: item.Title})
		}
	}
	if !publish(recent) {
		return errors.New("shortcut/unavailable")
	}
	return nil
}

// A retained shortcut may point at a deleted chat. Only a fresh list from the
// user's manually connected Host can turn the opaque selector back into an ID.
func (s *Service) ResolveHomeShortcut(ctx context.Context, connection, selector string) (string, error) {
	s.mu.Lock()
	c, err := s.activeLocked()
	owner := s.draftScope.owner
	current := connection == strconv.FormatUint(s.connectionGeneration, 10)
	s.mu.Unlock()
	if err != nil || !current {
		return "", errDisconnected
	}
	if owner == "" {
		return "", nil
	}
	rows, err := c.Sessions(ctx)
	if c != s.clientForConnection(connection) {
		return "", errDisconnected
	}
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if row.Internal || row.Blank || row.Origin == "subagent" || row.Origin == "side" {
			continue
		}
		if shortcutID(owner, row.SessionID) == selector {
			return row.SessionID, nil
		}
	}
	return "", nil
}
