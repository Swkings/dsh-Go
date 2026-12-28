//go:build darwin && !ios

package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// Only the Wails bundle built by build/desktop/package.py owns this item.
// Wails' generic disable path would also search for legacy LaunchAgents.
func macClientBundle(executable, bundle, identifier string) bool {
	return identifier == "io.github.swkings.dshgo" && filepath.IsAbs(bundle) && filepath.Ext(bundle) == ".app" &&
		executable == filepath.Join(bundle, "Contents", "MacOS", "dsh-go")
}

var loadLoginFramework = sync.OnceValue(func() bool {
	const framework = "/System/Library/Frameworks/ServiceManagement.framework/ServiceManagement"
	_, err := purego.Dlopen(framework, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	return err == nil
})

func desktopLoginItem(set *bool) (LoginItem, error) {
	exe, err := os.Executable()
	if err != nil {
		return LoginItem{}, errLoginItem
	}
	if filepath.Base(exe) != "dsh-go" {
		return LoginItem{}, nil
	}
	// The autorelease pool must drain on the thread that created it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !loadLoginFramework() {
		return LoginItem{}, errLoginItem
	}
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	bundle := objc.ID(objc.GetClass("NSBundle")).Send(objc.RegisterName("mainBundle"))
	property := func(key string) string {
		value := bundle.Send(objc.RegisterName(key))
		return objc.Send[string](value, objc.RegisterName("UTF8String"))
	}
	class := objc.ID(objc.GetClass("SMAppService"))
	if class == 0 || property("executablePath") != exe || !macClientBundle(exe, property("bundlePath"), property("bundleIdentifier")) {
		return LoginItem{}, nil
	}
	app := class.Send(objc.RegisterName("mainAppService"))
	if app == 0 {
		return LoginItem{}, errLoginItem
	}
	return macLoginService{
		status: func() int { return objc.Send[int](app, objc.RegisterName("status")) },
		change: func(on bool) bool {
			method := "unregisterAndReturnError:"
			if on {
				method = "registerAndReturnError:"
			}
			var failure objc.ID
			return objc.Send[bool](app, objc.RegisterName(method), &failure)
		},
		settings: func() { class.Send(objc.RegisterName("openSystemSettingsLoginItems")) },
	}.update(set)
}

type macLoginService struct {
	status   func() int
	change   func(bool) bool
	settings func()
}

// SMAppServiceStatusRequiresApproval is registered, but cannot launch.
// NotFound indicates a missing service, not a successful opt-out.
func (m macLoginService) read() (LoginItem, error) {
	switch m.status() {
	case 0: // SMAppServiceStatusNotRegistered
		return LoginItem{Supported: true}, nil
	case 1: // SMAppServiceStatusEnabled
		return LoginItem{Supported: true, On: true}, nil
	case 2: // SMAppServiceStatusRequiresApproval
		return LoginItem{Supported: true, NeedsApproval: true}, nil
	default:
		return LoginItem{}, errLoginItem
	}
}

func (m macLoginService) update(set *bool) (LoginItem, error) {
	state, err := m.read()
	if err != nil || set == nil {
		return state, err
	}
	// A pending registration can be withdrawn, but retrying register
	// cannot override the user's choice in System Settings.
	ok := true
	if *set != (state.On || state.NeedsApproval) {
		ok = m.change(*set)
		state, err = m.read()
		if err != nil {
			return state, err
		}
	}
	if *set && state.NeedsApproval {
		m.settings()
		return state, nil
	}
	if !ok || state.NeedsApproval || state.On != *set {
		return state, errLoginItem
	}
	return state, nil
}
