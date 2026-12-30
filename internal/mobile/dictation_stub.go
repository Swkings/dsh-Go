//go:build !ios || !cgo

package mobile

import "context"

func StopDictation() {}

func StartDictation(action, id, language string) func(context.Context, func(string)) (string, error) {
	return nil
}
