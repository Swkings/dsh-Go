//go:build !ios || !cgo

package mobile

func BindVoiceCall(func(string)) (func(string), func()) { return nil, nil }
