//go:build (android || ios) && cgo

package mobile

import "C"

var alertTaps chatAlertTaps

func OnChatAlertClick(listener func(string)) { alertTaps.listen(listener) }

//export dsh_chat_alert_click
func dsh_chat_alert_click(key *C.char) { alertTaps.click(C.GoString(key)) }
