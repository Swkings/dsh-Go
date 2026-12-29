//go:build !ios || !cgo

package mobile

import "context"

func SpeechRecorder() func(context.Context, string, string, int) (int, string, error) { return nil }

func DiscardRecording() {}
