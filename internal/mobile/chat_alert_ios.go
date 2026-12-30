//go:build ios && cgo

package mobile

/*
#include <stdint.h>
#include <stdlib.h>
void dsh_chat_alert(uintptr_t ticket, const char *action, const char *key, int option);
*/
import "C"

import (
	"errors"
	"runtime/cgo"
	"sync"
	"unsafe"
)

// A pending add must finish before cancellation, and a clear must finish its
// asynchronous identifier lookup before the next host starts posting.
var chatAlertCommands sync.Mutex

func chatAlertCommand(action, key string, option bool) (string, error) {
	chatAlertCommands.Lock()
	defer chatAlertCommands.Unlock()
	reply := make(chan string, 1)
	ticket := cgo.NewHandle(reply)
	defer ticket.Delete()
	op, tag := C.CString(action), C.CString(key)
	defer C.free(unsafe.Pointer(op))
	defer C.free(unsafe.Pointer(tag))
	var flag C.int
	if option {
		flag = 1
	}
	C.dsh_chat_alert(C.uintptr_t(ticket), op, tag, flag)
	state := <-reply
	if state == "error" {
		return "", errors.New("mobile/chat-alert-failed")
	}
	return state, nil
}

//export dsh_chat_alert_reply
func dsh_chat_alert_reply(ticket C.uintptr_t, state *C.char) {
	cgo.Handle(ticket).Value().(chan string) <- C.GoString(state)
}
