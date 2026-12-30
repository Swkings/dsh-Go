//go:build (!ios && !android) || !cgo

package mobile

func PublishShortcuts([]HomeShortcut) bool { return false }
