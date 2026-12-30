//go:build ios && cgo

package mobile

/*
#include <stdint.h>
#include <stdlib.h>
void dsh_speech_start(uintptr_t ticket, const char *language, const char *text);
void dsh_speech_stop(uintptr_t ticket);
*/
import "C"

import (
	"context"
	"errors"
	"runtime/cgo"
	"unsafe"
)

func StopSystemSpeech() { C.dsh_speech_stop(0) }

// Dispatch synchronously with respect to a host change. Only the waiter
// blocks for AVSpeechSynthesizer's terminal event.
func StartSystemSpeech(language, text string) func(context.Context) error {
	done := make(chan error, 1)
	ticket := cgo.NewHandle(done)
	lang, words := C.CString(language), C.CString(text)
	defer C.free(unsafe.Pointer(lang))
	defer C.free(unsafe.Pointer(words))
	C.dsh_speech_start(C.uintptr_t(ticket), lang, words)
	return func(ctx context.Context) error {
		defer ticket.Delete()
		stop := context.AfterFunc(ctx, func() { C.dsh_speech_stop(C.uintptr_t(ticket)) })
		defer stop()
		return <-done
	}
}

//export dsh_speech_reply
func dsh_speech_reply(ticket C.uintptr_t, failure *C.char) {
	var err error
	if code := C.GoString(failure); code != "" {
		err = errors.New(code)
	}
	cgo.Handle(ticket).Value().(chan error) <- err
}
