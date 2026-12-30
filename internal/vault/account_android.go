//go:build android

package vault

func (r Record) account() (string, error) { return string(r), nil }
