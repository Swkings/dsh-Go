//go:build server && ohos

package main

import (
	"context"
	"encoding/json"

	"github.com/Swkings/dsh-Go/internal/vault"
)

// Wails runs calls on worker goroutines. A document owns its pending native
// receipts even when the synchronous vault interface has no call context.
type draftStore struct {
	document context.Context
	bridge   *bridge
}

func (s draftStore) call(cmd command) ([]byte, error) {
	raw, err := s.bridge.requestNative(s.document, cmd)
	if err != nil {
		return nil, vault.ErrUnavailable
	}
	var result struct {
		OK    bool
		Error string
		Value json.RawMessage
	}
	if json.Unmarshal([]byte(raw), &result) != nil {
		return nil, vault.ErrInvalid
	}
	if !result.OK {
		if result.Error == "vault/invalid" {
			return nil, vault.ErrInvalid
		}
		return nil, vault.ErrUnavailable
	}
	// Missing and malformed responses must never turn a failed read into
	// an empty draft list that the next save would overwrite.
	if cmd.Action != "draft.read" || string(result.Value) == "null" {
		return nil, nil
	}
	var value string
	if json.Unmarshal(result.Value, &value) != nil {
		return nil, vault.ErrInvalid
	}
	return []byte(value), nil
}

func (s draftStore) Read() ([]byte, error) {
	return s.call(command{Action: "draft.read"})
}

func (s draftStore) Write(data []byte) error {
	value := string(data)
	_, err := s.call(command{Action: "draft.write", Value: &value})
	return err
}

func (s draftStore) Delete() error {
	_, err := s.call(command{Action: "draft.delete"})
	return err
}
