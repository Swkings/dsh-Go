//go:build (!android && !ios) || !cgo

package mobile

func WidgetUpdater() func(WidgetState) bool { return nil }
