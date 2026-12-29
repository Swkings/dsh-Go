package main

import (
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

type windowBounds struct {
	Normal    application.Rect `json:"normal"`
	Maximized bool             `json:"maximized"`
	SizeOnly  bool             `json:"sizeOnly,omitempty"`
}

func readWindowBounds(path string) windowBounds {
	var b windowBounds
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &b) != nil {
		return windowBounds{}
	}
	return b
}

func (b windowBounds) write(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	return share.WriteFile(path, data)
}

// Use the same logical work area and draggable title strip as DesktopWindow.reachable.
func reachableWindow(r, area application.Rect) bool {
	left, top := max(r.X, area.X), max(r.Y, area.Y)
	bottom := area.Y + area.Height
	return min(r.X+r.Width, area.X+area.Width)-left >= 120 &&
		min(r.Y+r.Height, bottom)-top >= 60 &&
		min(r.Y+40, bottom)-top >= 24
}

func (b windowBounds) placeable(screens []*application.Screen, sizeOnly bool) bool {
	r := b.Normal
	// Wails passes dimensions and positions to signed 32-bit native APIs.
	if r.Width < 880 || r.Height < 600 || r.Width > math.MaxInt32 || r.Height > math.MaxInt32 {
		return false
	}
	if sizeOnly || b.SizeOnly {
		return true
	}
	if r.X < math.MinInt32 || r.Y < math.MinInt32 || r.X > math.MaxInt32 || r.Y > math.MaxInt32 {
		return false
	}
	for _, s := range screens {
		area := s.WorkArea
		if area.Width == 0 || area.Height == 0 {
			area = s.Bounds
		}
		if reachableWindow(r, area) {
			return true
		}
	}
	return false
}

func (b windowBounds) restore(w application.Window, screens []*application.Screen, sizeOnly bool) bool {
	if !w.IsVisible() || len(screens) == 0 {
		return false
	}
	if w.IsMinimised() || w.IsFullscreen() || w.IsMaximised() {
		return true
	}
	if b.placeable(screens, sizeOnly) {
		r := b.Normal
		// AppKit measures the top edge using the window's current height.
		w.SetSize(r.Width, r.Height)
		if !sizeOnly {
			if b.SizeOnly {
				w.Center()
			} else {
				w.SetPosition(r.X, r.Y)
			}
		}
	}
	if b.Maximized {
		w.Maximise()
	}
	return true
}

func (b windowBounds) capture(w application.Window, sizeOnly bool) windowBounds {
	if !w.IsVisible() || w.IsMinimised() || w.IsFullscreen() {
		return b
	}
	b.Maximized = w.IsMaximised()
	if !b.Maximized {
		b.Normal = w.Bounds()
		b.SizeOnly = sizeOnly
		if sizeOnly {
			b.Normal.X, b.Normal.Y = 0, 0
		}
	}
	return b
}

// Wails 3.2.0 uses XTranslateCoordinates / XMoveWindow on GTK4. Only
// the position is in pixels. GTK still provides the size in logical units.
type x11Window struct {
	application.Window
	screens *application.ScreenManager
}

func (w x11Window) Bounds() application.Rect {
	r := w.Window.Bounds()
	p := w.screens.PhysicalToDipPoint(application.Point{X: r.X, Y: r.Y})
	r.X, r.Y = p.X, p.Y
	return r
}

func (w x11Window) SetPosition(x, y int) {
	p := w.screens.DipToPhysicalPoint(application.Point{X: x, Y: y})
	w.Window.SetPosition(p.X, p.Y)
}

func waylandWindow() bool {
	return runtime.GOOS == "linux" && os.Getenv("GDK_BACKEND") != "x11" &&
		(os.Getenv("GDK_BACKEND") == "wayland" || os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland")
}

func rememberWindowBounds(app *application.App, w application.Window) {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return
	}
	path := filepath.Join(dir, "dsh-go", "window.json")
	saved := readWindowBounds(path)
	sizeOnly := waylandWindow()
	frame := w

	// Wails dispatches listeners on goroutines. Keep geometry, readiness and
	// timer changes on the native thread, including the final close hook.
	ready := false
	var pending *time.Timer
	save := func() {
		if !ready {
			return
		}
		current := saved.capture(frame, sizeOnly)
		if current == saved {
			return
		}
		if err := current.write(path); err != nil {
			log.Print("Could not save window placement")
			return
		}
		saved = current
	}
	// The screen cache fills during Run. WebView2 can be ready before the
	// window is visible. Wait for both, including on a hidden tray launch.
	start := func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			if !ready && app.Context().Err() == nil {
				if runtime.GOOS == "linux" && !sizeOnly && app.Env.Info().PlatformInfo["gtk4-runtime"] != nil {
					frame = x11Window{w, app.Screen}
				}
				ready = saved.restore(frame, app.Screen.GetAll(), sizeOnly)
			}
		})
	}
	w.OnWindowEvent(events.Common.WindowRuntimeReady, start)
	w.OnWindowEvent(events.Common.WindowShow, start)
	w.OnWindowEvent(events.Common.WindowFocus, start)
	schedule := func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			if !ready {
				return
			}
			if pending != nil {
				pending.Stop()
			}
			pending = time.AfterFunc(500*time.Millisecond, func() {
				if app.Context().Err() == nil {
					application.InvokeAsync(save)
				}
			})
		})
	}
	for _, event := range []events.WindowEventType{events.Common.WindowDidMove, events.Common.WindowDidResize,
		events.Common.WindowMaximise, events.Common.WindowUnMaximise, events.Common.WindowLostFocus} {
		w.OnWindowEvent(event, schedule)
	}
	// A close-to-tray hook can hide the window and cancel later callbacks.
	w.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) { application.InvokeSync(save) })
	app.OnShutdown(func() {
		if pending != nil {
			pending.Stop()
		}
		save()
		ready = false
	})
}
