package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Share the current user's NSIS shortcut. A separate Run value would launch
// a second copy after sign-in and survive the installer's uninstall.
func desktopLoginItem(set *bool) (LoginItem, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_Startup, windows.KF_FLAG_DONT_VERIFY)
	if err != nil {
		return LoginItem{}, errLoginItem
	}
	exe, err := os.Executable()
	if err != nil {
		return LoginItem{}, errLoginItem
	}
	return windowsLoginItem(filepath.Join(dir, "DSH Go (Wails).lnk"), exe, set)
}

func windowsLoginItem(path, exe string, set *bool) (LoginItem, error) {
	name, _ := windows.UTF16PtrFromString(path)
	read := func() (LoginItem, error) {
		item := LoginItem{Supported: true}
		attrs, err := windows.GetFileAttributes(name)
		if errors.Is(err, os.ErrNotExist) {
			return item, nil
		}
		if err != nil {
			return item, errLoginItem
		}
		if attrs&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != 0 {
			return item, errLoginConflict
		}
		if err := loginShortcut(name, exe, false); err != nil {
			return item, err
		}
		item.On = true
		return item, nil
	}
	item, err := read()
	if err != nil || set == nil || *set == item.On {
		return item, err
	}
	if *set {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return item, errLoginItem
		}
		// MoveFile fails if another installer claimed the name since read().
		temp, err := os.CreateTemp("", "dsh-go-login-*.lnk")
		if err != nil {
			return item, errLoginItem
		}
		defer os.Remove(temp.Name())
		source, _ := windows.UTF16PtrFromString(temp.Name())
		if temp.Close() != nil || loginShortcut(source, exe, true) != nil {
			return item, errLoginItem
		}
		if err := windows.MoveFile(source, name); errors.Is(err, os.ErrExist) {
			return item, errLoginConflict
		} else if err != nil {
			return item, errLoginItem
		}
	} else if err := windows.DeleteFile(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return item, errLoginItem
	}
	return read()
}

type loginCOM struct{ table *uintptr }

var createLoginLink = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")

//go:uintptrescapes
func (obj *loginCOM) call(slot int, args ...uintptr) bool {
	method := *(*uintptr)(unsafe.Add(unsafe.Pointer(obj.table), uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	hr, _, _ := syscall.SyscallN(method, append([]uintptr{uintptr(unsafe.Pointer(obj))}, args...)...)
	return uint32(hr) == 0
}

// Use the same IShellLinkW and IPersistFile interfaces as NSIS. Read the raw
// path without resolving a moved target or attempting a network search.
func loginShortcut(path *uint16, exe string, create bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	switch windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED) {
	case nil, syscall.Errno(1): // S_OK or S_FALSE
		defer windows.CoUninitialize()
	case syscall.Errno(0x80010106): // The thread already has a different COM apartment.
	default:
		return errLoginItem
	}
	const (
		query, release            = 0, 2
		load, save                = 5, 6
		getPath, setDir           = 3, 9
		getArgs, setArgs, setPath = 10, 11, 20
		rawPath                   = 4
	)
	class, _ := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")
	shell, _ := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}")
	persist, _ := windows.GUIDFromString("{0000010B-0000-0000-C000-000000000046}")
	var link, file *loginCOM
	hr, _, _ := createLoginLink.Call(uintptr(unsafe.Pointer(&class)), 0, 1,
		uintptr(unsafe.Pointer(&shell)), uintptr(unsafe.Pointer(&link)))
	if uint32(hr) != 0 {
		return errLoginItem
	}
	defer link.call(release)
	if !link.call(query, uintptr(unsafe.Pointer(&persist)), uintptr(unsafe.Pointer(&file))) {
		return errLoginItem
	}
	defer file.call(release)
	if create {
		target, _ := windows.UTF16PtrFromString(exe)
		dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
		args, _ := windows.UTF16PtrFromString("--minimized")
		if !link.call(setPath, uintptr(unsafe.Pointer(target))) || !link.call(setDir, uintptr(unsafe.Pointer(dir))) ||
			!link.call(setArgs, uintptr(unsafe.Pointer(args))) || !file.call(save, uintptr(unsafe.Pointer(path)), 1) {
			return errLoginItem
		}
		return nil
	}
	var buf [32768]uint16
	if !file.call(load, uintptr(unsafe.Pointer(path)), 0) ||
		!link.call(getPath, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, rawPath) ||
		!strings.EqualFold(windows.UTF16ToString(buf[:]), exe) ||
		!link.call(getArgs, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))) ||
		windows.UTF16ToString(buf[:]) != "--minimized" {
		return errLoginConflict
	}
	return nil
}
