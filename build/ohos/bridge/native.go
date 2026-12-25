//go:build server && ohos && cgo

package main

/*
#include <stdint.h>
typedef void (*dsh_listener)(void *, const char *, size_t);
static inline void notify_view(dsh_listener listener, void *view, const char *data, size_t size) {
	listener(view, data, size);
}
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"
)

//export dsh_open
func dsh_open(listener C.dsh_listener, view unsafe.Pointer) C.uintptr_t {
	b, err := open(func(data []byte) {
		// The N-API trampoline copies the message before returning.
		C.notify_view(listener, view, (*C.char)(unsafe.Pointer(unsafe.SliceData(data))), C.size_t(len(data)))
	})
	if err != nil {
		return 0
	}
	return C.uintptr_t(cgo.NewHandle(b))
}

//export dsh_send
func dsh_send(id C.uintptr_t, data *C.char, size C.size_t) C.int {
	b := cgo.Handle(id).Value().(*bridge)
	if b.send(unsafe.Slice((*byte)(unsafe.Pointer(data)), int(size))) {
		return 1
	}
	return 0
}

//export dsh_close
func dsh_close(id C.uintptr_t) {
	h := cgo.Handle(id)
	h.Value().(*bridge).close()
	h.Delete()
}
