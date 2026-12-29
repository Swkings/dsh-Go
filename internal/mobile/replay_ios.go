//go:build ios && cgo

package mobile

/*
#include <stdint.h>
#include <stdlib.h>
#include <stdbool.h>
int dsh_replay_resolve(const char *ticket, uintptr_t request);
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"
)

//export dsh_replay_update
func dsh_replay_update(ticket *C.char, withdrawn C.bool) {
	if withdrawn {
		withdrawReplay(C.GoString(ticket))
	} else {
		offerReplay(C.GoString(ticket))
	}
}

type replayDocument struct {
	raw []byte
	err error
}

func resolveReplay(id string, accept bool) ([]byte, error) {
	ticket := C.CString(id)
	defer C.free(unsafe.Pointer(ticket))
	var read replayDocument
	var h cgo.Handle
	if accept {
		read.err = errReplayRead
		h = cgo.NewHandle(&read)
		defer h.Delete()
	}
	switch C.dsh_replay_resolve(ticket, C.uintptr_t(h)) {
	case 0:
		return nil, errReplayStale
	case -1:
		return nil, errReplayRead
	}
	return read.raw, read.err
}

//export dsh_replay_read
func dsh_replay_read(request C.uintptr_t, path *C.char) {
	read := cgo.Handle(request).Value().(*replayDocument)
	read.raw, read.err = readReplayDocument(C.GoString(path))
}
