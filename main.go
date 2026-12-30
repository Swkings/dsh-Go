package main

import (
	"embed"
	"io/fs"
	"log"
	"os"
	"runtime"
	"slices"
	"sync"

	"github.com/Swkings/dsh-Go/internal/desktop"
	"github.com/Swkings/dsh-Go/internal/live2d"
	"github.com/Swkings/dsh-Go/internal/mobile"
	"github.com/Swkings/dsh-Go/internal/workshop"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

const appID = "io.github.swkings.dshgo"

//go:embed app/assets/pets app/assets/companion/index.html app/assets/companion/stage.css app/assets/companion/*.js
var builtins embed.FS

func init() {
	workshop.BuiltinPets, _ = fs.Sub(builtins, "app/assets/pets")
	live2d.Assets, _ = fs.Sub(builtins, "app/assets/companion")
}

func singleInstance() *application.SingleInstanceOptions {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return nil
	}
	return &application.SingleInstanceOptions{
		UniqueID: appID,
		OnSecondInstanceLaunch: func(application.SecondInstanceData) {
			if window, ok := application.Get().Window.GetByName("main"); ok {
				bringForward(window)
			}
		},
	}
}

func main() {
	service := desktop.New(func(name string, value any) {
		application.Get().Event.Emit(name, value)
	})
	app := application.New(application.Options{
		Name:           "DSH Go",
		Services:       []application.Service{application.NewService(service)},
		Assets:         application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac:            application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		Linux:          application.LinuxOptions{ApplicationID: appID},
		SingleInstance: singleInstance(),
	})
	tray := hasTray()
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: "main", Title: "DSH Go", Width: 1240, Height: 820,
		Hidden:           tray && slices.Contains(os.Args[1:], "--minimized"),
		BackgroundColour: application.NewRGB(248, 249, 252),
		URL:              "/",
	})
	rememberWindowBounds(app, window)
	if runtime.GOOS == "ios" {
		// Wails registers native iOS listeners only after the window exists.
		watchNavigation := sync.OnceFunc(func() {
			window.OnWindowEvent(events.IOS.WebViewDidStartNavigation, func(*application.WindowEvent) {
				mobile.DiscardRecording()
				mobile.StopSystemSpeech()
				mobile.StopDictation()
			})
		})
		window.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
			watchNavigation()
			mobile.WidgetReady(window.ExecJS)
			mobile.ShortcutReady(window.ExecJS)
		})
	}
	if tray {
		service.UpdateTray = installTray(app, window, service)
	}
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
