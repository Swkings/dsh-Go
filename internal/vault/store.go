// Package vault stores application credentials outside the WebView.
package vault

import "errors"

var (
	ErrUnavailable = errors.New("vault/unavailable")
	ErrInvalid     = errors.New("vault/invalid")
)

// Each Store owns a single record. A nil payload means it has not been created.
type Store interface {
	Read() ([]byte, error)
	Write([]byte) error
	Delete() error
}

type Record string
