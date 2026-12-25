//go:build !android || !cgo

package mobile

func WidgetUpdater() func(WidgetState) bool { return nil }
