//go:build ios && cgo

package mobile

/*
#cgo ios LDFLAGS: -framework QuickLook
#include <stdint.h>
#include <stdlib.h>
#include <stdbool.h>
void dsh_document_show(uintptr_t ticket, const char *path, bool chooser);
void dsh_document_cancel(uintptr_t ticket);
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"
)

func DocumentViewer() DocumentOpener {
	return documentOpener(exportCache, func(r *documentRequest, path string, chooser bool) func() {
		ticket := C.uintptr_t(cgo.NewHandle(r))
		source := C.CString(path)
		defer C.free(unsafe.Pointer(source))
		C.dsh_document_show(ticket, source, C.bool(chooser))
		return func() { C.dsh_document_cancel(ticket) }
	})
}

//export dsh_document_live
func dsh_document_live(ticket C.uintptr_t) C.bool {
	return C.bool(cgo.Handle(ticket).Value().(*documentRequest).ctx.Err() == nil)
}

//export dsh_document_complete
func dsh_document_complete(ticket C.uintptr_t, ok C.bool) {
	h := cgo.Handle(ticket)
	r := h.Value().(*documentRequest)
	h.Delete()
	r.done <- bool(ok)
}
