//go:build cgo && (android || ios)

package mobile

/*
#cgo ios CFLAGS: -x objective-c -fobjc-arc
#cgo ios LDFLAGS: -framework UIKit -framework Foundation
#include <stdlib.h>
char *dsh_export_cache(void);
int dsh_save_document(const char *path);
*/
import "C"

import "unsafe"

var picker = documentPicker{done: make(chan int, 1)}

func exportCache() string {
	cache := C.dsh_export_cache()
	defer C.free(unsafe.Pointer(cache))
	return C.GoString(cache)
}

func ExportFile(name string, write func(string) error) (bool, error) {
	return picker.save(exportCache(), name, write, func(path string) bool {
		source := C.CString(path)
		defer C.free(unsafe.Pointer(source))
		return C.dsh_save_document(source) != 0
	})
}

//export dsh_save_complete
func dsh_save_complete(status C.int) {
	picker.done <- int(status)
}
