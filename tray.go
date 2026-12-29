package main

import (
	"context"
	_ "embed"
	"runtime"
	"time"

	"github.com/Swkings/dsh-Go/internal/desktop"
	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed app/linux/runner/resources/app_icon.png
var appIcon []byte

//go:embed app/assets/brand/menu_bar.png
var menuBarIcon []byte

func hasTray() bool {
	switch runtime.GOOS {
	case "windows", "darwin":
		return true
	case "linux":
		// A D-Bus session alone doesn't imply there's a panel to reopen us.
		bus, err := dbus.ConnectSessionBus()
		if err != nil {
			return false
		}
		defer bus.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		const watcher = "org.kde.StatusNotifierWatcher"
		var registered dbus.Variant
		err = bus.Object(watcher, "/StatusNotifierWatcher").CallWithContext(ctx,
			"org.freedesktop.DBus.Properties.Get", 0, watcher, "IsStatusNotifierHostRegistered").Store(&registered)
		return err == nil && registered.Value() == true
	default:
		return false
	}
}

func bringForward(window application.Window) {
	window.Show()
	window.UnMinimise()
	window.Focus()
}

func installTray(app *application.App, window *application.WebviewWindow, service *desktop.Service) func(desktop.NativeLabels) {
	show := func() { bringForward(window) }
	menu := app.NewMenu()
	open := menu.Add("打开 DSH Go").OnClick(func(*application.Context) { show() })
	pair := menu.Add("配对手机").OnClick(func(*application.Context) {
		show()
		app.Event.Emit("desktop:pair")
	})
	menu.AddSeparator()
	quit := menu.Add("退出").OnClick(func(*application.Context) { app.Quit() })
	tray := app.SystemTray.New().SetMenu(menu)
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(menuBarIcon)
	} else {
		tray.SetIcon(appIcon).OnClick(show)
	}
	tray.SetTooltip("DSH Go")
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		// A panel can disappear after launch. Never hide an unreachable window.
		on, err := service.DesktopCloseToTray()
		if err != nil || on == nil || !*on || !hasTray() {
			return
		}
		window.Hide()
		e.Cancel()
	})
	return func(labels desktop.NativeLabels) {
		application.InvokeAsync(func() {
			open.SetLabel(labels.Open)
			pair.SetLabel(labels.Pair)
			quit.SetLabel(labels.Quit)
			menu.Update()
		})
	}
}
