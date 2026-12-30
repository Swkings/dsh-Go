//go:build !ios || !cgo

package mobile

import "context"

func StopSystemSpeech() {}

func StartSystemSpeech(language, text string) func(context.Context) error { return nil }
