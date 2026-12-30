//go:build android && cgo

package mobile

/*
int dsh_publish_shortcuts(const unsigned char *data, int size);
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

func PublishShortcuts(items []HomeShortcut) bool {
	raw, _ := json.Marshal(items)
	return C.dsh_publish_shortcuts((*C.uchar)(unsafe.Pointer(unsafe.SliceData(raw))), C.int(len(raw))) != 0
}
