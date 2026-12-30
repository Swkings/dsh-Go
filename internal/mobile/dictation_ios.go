//go:build ios && cgo

package mobile

/*
#include <stdint.h>
#include <stdlib.h>
void dsh_dictation(uintptr_t ticket, const char *action, const char *id, const char *language);
*/
import "C"

import (
	"context"
	"errors"
	"runtime/cgo"
	"unsafe"
)

type dictationResult struct {
	text string
	err  error
}

type dictationTicket struct {
	partial chan string
	done    chan dictationResult
}

func sendDictation(ticket cgo.Handle, action, id, language string) {
	command, key, locale := C.CString(action), C.CString(id), C.CString(language)
	defer C.free(unsafe.Pointer(command))
	defer C.free(unsafe.Pointer(key))
	defer C.free(unsafe.Pointer(locale))
	C.dsh_dictation(C.uintptr_t(ticket), command, key, locale)
}

func StopDictation() { sendDictation(0, "reset", "", "") }

func StartDictation(action, id, language string) func(context.Context, func(string)) (string, error) {
	reply := &dictationTicket{make(chan string, 1), make(chan dictationResult, 1)}
	ticket := cgo.NewHandle(reply)
	sendDictation(ticket, action, id, language)
	return func(ctx context.Context, partial func(string)) (string, error) {
		defer ticket.Delete()
		if action == "device" || action == "apple" {
			stop := context.AfterFunc(ctx, func() { sendDictation(0, "cancel", id, "") })
			defer stop()
		}
		for {
			select {
			case text := <-reply.partial:
				partial(text)
			case result := <-reply.done:
				return result.text, result.err
			}
		}
	}
}

//export dsh_dictation_reply
func dsh_dictation_reply(ticket C.uintptr_t, kind C.int, value *C.char) {
	reply := cgo.Handle(ticket).Value().(*dictationTicket)
	text := C.GoString(value)
	switch kind {
	case 1:
		// Recognition callbacks run on the UI thread. Partial hypotheses are
		// replaceable and the final transcript has a dedicated channel.
		select {
		case reply.partial <- text:
		default:
		}
	case 0:
		reply.done <- dictationResult{text: text}
	default:
		reply.done <- dictationResult{err: errors.New(text)}
	}
}
