//go:build server && ohos

package main

import (
	"context"
	"encoding/json"

	"github.com/Swkings/dsh-Go/internal/vault"
)

// Wails runs calls on worker goroutines. A document owns its pending native
// receipts even when the synchronous vault interface has no call context.
type nativeStore struct {
	document context.Context
	bridge   *bridge
	record   string
}

func (s nativeStore) call(action string, value *string) ([]byte, error) {
	raw, err := s.bridge.requestNative(s.document, command{Action: s.record + "." + action, Value: value})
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
	// an empty record that the next save would overwrite.
	if action != "read" || string(result.Value) == "null" {
		return nil, nil
	}
	var stored string
	if json.Unmarshal(result.Value, &stored) != nil {
		return nil, vault.ErrInvalid
	}
	return []byte(stored), nil
}

func (s nativeStore) Read() ([]byte, error) {
	return s.call("read", nil)
}

func (s nativeStore) Write(data []byte) error {
	value := string(data)
	_, err := s.call("write", &value)
	return err
}

func (s nativeStore) Delete() error {
	_, err := s.call("delete", nil)
	return err
}
