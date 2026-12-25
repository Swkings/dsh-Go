//go:build android && cgo

package mobile

/*
#include <stdlib.h>
char *dsh_pet_control(const char *, const char *, const unsigned char *, int);
*/
import "C"

import (
	"encoding/json"
	"unsafe"
)

func PetControl(action string, animation, sheet []byte) PetStatus {
	command := C.CString(action)
	defer C.free(unsafe.Pointer(command))
	layout := C.CString(string(animation))
	defer C.free(unsafe.Pointer(layout))
	reply := C.dsh_pet_control(command, layout, (*C.uchar)(unsafe.Pointer(unsafe.SliceData(sheet))), C.int(len(sheet)))
	var status PetStatus
	if reply != nil {
		defer C.free(unsafe.Pointer(reply))
		if json.Unmarshal([]byte(C.GoString(reply)), &status) == nil {
			status.Supported = true
			return status
		}
	}
	return PetStatus{Supported: true, Issue: "unavailable"}
}

//export dsh_pet_exchange
func dsh_pet_exchange(data *C.char, size C.int) *C.char {
	return C.CString(string(petExchange(C.GoBytes(unsafe.Pointer(data), size))))
}
