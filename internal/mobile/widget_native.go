//go:build (android || ios) && cgo

package mobile

/*
#include <stdlib.h>
int dsh_update_widget(const char *activity, long long remaining_ms);
*/
import "C"

import "unsafe"

func WidgetUpdater() func(WidgetState) bool {
	return func(state WidgetState) bool {
		name := C.CString(state.Activity)
		defer C.free(unsafe.Pointer(name))
		return C.dsh_update_widget(name, C.longlong(state.RemainingMS)) != 0
	}
}
