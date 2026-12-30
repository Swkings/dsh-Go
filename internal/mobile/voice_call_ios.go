//go:build ios && cgo

package mobile

/*
#include <stdlib.h>
void dsh_voice_call(const char *command);
*/
import "C"

import (
	"sync/atomic"
	"unsafe"
)

var voiceEvents atomic.Pointer[func(string)]

// An old window may finish shutting down after its replacement has bound.
func BindVoiceCall(event func(string)) (post func(string), unbind func()) {
	voiceEvents.Store(&event)
	return func(message string) {
		value := C.CString(message)
		defer C.free(unsafe.Pointer(value))
		C.dsh_voice_call(value)
	}, func() { voiceEvents.CompareAndSwap(&event, nil) }
}

//export dsh_voice_call_event
func dsh_voice_call_event(message *C.char) {
	if event := voiceEvents.Load(); event != nil {
		(*event)(C.GoString(message))
	}
}
