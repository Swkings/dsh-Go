//go:build ios && cgo

package mobile

/*
#include <stdint.h>
#include <stdlib.h>
void dsh_record(const char *action, const char *id, int seconds, uintptr_t ticket);
*/
import "C"

import (
	"context"
	"encoding/base64"
	"errors"
	"runtime/cgo"
	"unsafe"
)

type recordingReply struct {
	length int
	wav    []byte
	err    error
}

func sendRecording(action, id string, seconds int, ticket cgo.Handle) {
	command, key := C.CString(action), C.CString(id)
	defer C.free(unsafe.Pointer(command))
	defer C.free(unsafe.Pointer(key))
	C.dsh_record(command, key, C.int(seconds), C.uintptr_t(ticket))
}

func DiscardRecording() { sendRecording("reset", "", 0, 0) }

func SpeechRecorder() func(context.Context, string, string, int) (int, string, error) {
	return func(ctx context.Context, action, id string, seconds int) (int, string, error) {
		done := make(chan recordingReply, 1)
		ticket := cgo.NewHandle(done)
		defer ticket.Delete()
		sendRecording(action, id, seconds, ticket)
		if action != "cancel" {
			// The permission dialog may outlive the page. A keyed cancellation
			// completes its original ticket and cannot stop a later capture.
			stop := context.AfterFunc(ctx, func() { sendRecording("cancel", id, 0, 0) })
			defer stop()
		}
		result := <-done
		return result.length, base64.StdEncoding.EncodeToString(result.wav), result.err
	}
}

//export dsh_record_reply
func dsh_record_reply(ticket C.uintptr_t, failure *C.char, length C.int, audio unsafe.Pointer) {
	result := recordingReply{length: int(length)}
	if code := C.GoString(failure); code != "" {
		result.err = errors.New(code)
	} else if audio != nil {
		result.wav = C.GoBytes(audio, length)
	}
	cgo.Handle(ticket).Value().(chan recordingReply) <- result
}
