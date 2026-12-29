//go:build ios && cgo

package mobile

import "C"

//export dsh_widget_open
func dsh_widget_open() {
	widgetTap.open()
}
