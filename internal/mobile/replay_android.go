//go:build android && cgo

package mobile

/*
#include <stdlib.h>
int dsh_resolve_replay(const char *, int, unsigned char **, int);
*/
import "C"

import (
	"errors"
	"unsafe"
)

//export dsh_replay_leave
func dsh_replay_leave() { leaveReplayPage() }

//export dsh_replay_notice
func dsh_replay_notice(id *C.char, withdraw C.int) {
	if withdraw != 0 {
		withdrawReplay(C.GoString(id))
	} else {
		offerReplay(C.GoString(id))
	}
}

func resolveReplay(id string, accept bool) ([]byte, error) {
	key := C.CString(id)
	defer C.free(unsafe.Pointer(key))
	var read C.int
	if accept {
		read = 1
	}
	var raw *C.uchar
	n := C.dsh_resolve_replay(key, read, &raw, replayFileLimit+1)
	defer C.free(unsafe.Pointer(raw))
	if !accept {
		return nil, nil
	}
	if n == 0 {
		return nil, errReplayStale
	}
	if n > 0 {
		result := C.GoBytes(unsafe.Pointer(raw), n)
		switch result[0] {
		case 0:
			return result[1:], nil
		case 2:
			return nil, errors.New("share/too-large")
		case 3:
			return nil, errors.New("share/too-many")
		}
	}
	return nil, errors.New("share/read")
}
