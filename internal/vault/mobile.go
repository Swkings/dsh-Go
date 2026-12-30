//go:build android || ios

package vault

import "github.com/wailsapp/wails/v3/pkg/application"

func (r Record) Read() ([]byte, error) {
	key, err := r.account()
	if err != nil {
		return nil, err
	}
	value, found, err := application.Mobile.SecureGet(key)
	if err != nil {
		return nil, ErrUnavailable
	}
	if !found {
		return nil, nil
	}
	return []byte(value), nil
}

func (r Record) Write(data []byte) error {
	key, err := r.account()
	if err != nil {
		return err
	}
	if application.Mobile.SecureSet(key, string(data)) != nil {
		return ErrUnavailable
	}
	return nil
}

func (r Record) Delete() error {
	key, err := r.account()
	if err != nil {
		return err
	}
	if application.Mobile.SecureDelete(key) != nil {
		return ErrUnavailable
	}
	return nil
}
