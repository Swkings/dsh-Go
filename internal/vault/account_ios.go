//go:build ios && cgo

package vault

/*
#cgo LDFLAGS: -framework Foundation
#include <stdlib.h>
int dsh_vault_no_backup(const char *path);
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var keychainInstallation installation

func (r Record) account() (string, error) {
	return keychainInstallation.account(r, application.Mobile.StoragePath, excludeFromBackup)
}

func excludeFromBackup(path string) bool {
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	return C.dsh_vault_no_backup(name) != 0
}
