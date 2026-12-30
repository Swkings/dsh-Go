//go:build android && cgo

package mobile

/*
#include <stdlib.h>
char *dsh_chat_alert(const char *, const char *, int);
*/
import "C"

import "unsafe"

var alertTaps chatAlertTaps

func OnChatAlertClick(listener func(string)) { alertTaps.listen(listener) }

//export dsh_chat_alert_click
func dsh_chat_alert_click(key *C.char) { alertTaps.click(C.GoString(key)) }

func chatAlertCommand(action, key string, option bool) (string, error) {
	op, tag := C.CString(action), C.CString(key)
	defer C.free(unsafe.Pointer(op))
	defer C.free(unsafe.Pointer(tag))
	var flag C.int
	if option {
		flag = 1
	}
	state := C.dsh_chat_alert(op, tag, flag)
	if state == nil {
		return "", errUnavailable
	}
	defer C.free(unsafe.Pointer(state))
	return C.GoString(state), nil
}
