//go:build cgo && (android || (ios && mobile_engine))

package mobile

/*
#include <stdlib.h>
int dsh_mobile_available(void);
char *dsh_mobile_command(const char *action);
*/
import "C"

import "unsafe"

func Available() bool { return C.dsh_mobile_available() != 0 }

func invoke(action string) (snapshot, error) {
	arg := C.CString(action)
	defer C.free(unsafe.Pointer(arg))
	data := C.dsh_mobile_command(arg)
	if data == nil {
		return snapshot{}, errUnavailable
	}
	defer C.free(unsafe.Pointer(data))
	return decode(C.GoString(data))
}
