//go:build android || ios

package vault

import "github.com/wailsapp/wails/v3/pkg/application"

func (r Record) Read() ([]byte, error) {
	value, found, err := application.Mobile.SecureGet(string(r))
	if err != nil {
		return nil, ErrUnavailable
	}
	if !found {
		return nil, nil
	}
	return []byte(value), nil
}

func (r Record) Write(data []byte) error {
	if application.Mobile.SecureSet(string(r), string(data)) != nil {
		return ErrUnavailable
	}
	return nil
}

func (r Record) Delete() error {
	if application.Mobile.SecureDelete(string(r)) != nil {
		return ErrUnavailable
	}
	return nil
}
