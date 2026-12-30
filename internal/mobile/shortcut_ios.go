//go:build ios && cgo

package mobile

/*
#include <stdlib.h>
void dsh_publish_shortcuts(const char *json);
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

//export dsh_shortcut_open
func dsh_shortcut_open(action *C.char) {
	shortcuts.open(C.GoString(action))
}

func PublishShortcuts(items []HomeShortcut) bool {
	raw, _ := json.Marshal(items)
	payload := C.CString(string(raw))
	defer C.free(unsafe.Pointer(payload))
	C.dsh_publish_shortcuts(payload)
	return true
}
