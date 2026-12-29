//go:build !ios || !cgo

package mobile

func DocumentViewer() DocumentOpener { return nil }
