package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type boundsWindow struct {
	application.Window
	rect                                     application.Rect
	hidden, minimized, maximized, fullscreen bool
	moved, centered                          bool
}

func (w *boundsWindow) IsVisible() bool          { return !w.hidden }
func (w *boundsWindow) IsMinimised() bool        { return w.minimized }
func (w *boundsWindow) IsMaximised() bool        { return w.maximized }
func (w *boundsWindow) IsFullscreen() bool       { return w.fullscreen }
func (w *boundsWindow) Bounds() application.Rect { return w.rect }
func (w *boundsWindow) SetSize(width, height int) application.Window {
	if w.maximized {
		panic("normal bounds must be restored before maximizing")
	}
	w.rect.Width, w.rect.Height = width, height
	return w
}
func (w *boundsWindow) SetPosition(x, y int) {
	w.rect.X, w.rect.Y = x, y
	w.moved = true
}
func (w *boundsWindow) Center()                      { w.centered = true }
func (w *boundsWindow) Maximise() application.Window { w.maximized = true; return w }

// Mirrors the Flutter desktop boundary test, including the title strip.
func TestWindowBoundsReachable(t *testing.T) {
	screen := application.Rect{Width: 1920, Height: 1080}
	for _, tt := range []struct {
		x, y int
		want bool
	}{
		{0, -100, false}, {-840, -16, true}, {-841, 0, false}, {0, -17, false}, {0, 1040, false}, {1800, 1020, true}, {1801, 1020, false},
	} {
		r := application.Rect{X: tt.x, Y: tt.y, Width: 960, Height: 720}
		if got := reachableWindow(r, screen); got != tt.want {
			t.Errorf("(%d,%d) reachable=%v", tt.x, tt.y, got)
		}
	}
}

func TestWindowBoundsRestore(t *testing.T) {
	screens := []*application.Screen{
		{Bounds: application.Rect{Width: 1920, Height: 1080}, WorkArea: application.Rect{Y: 28, Width: 1920, Height: 1052}},
		{Bounds: application.Rect{X: -1600, Width: 1600, Height: 1000}},
	}
	normal := application.Rect{X: -1450, Y: 80, Width: 880, Height: 600}
	initial := application.Rect{X: 340, Y: 130, Width: 1240, Height: 820}
	saved := windowBounds{Normal: normal, Maximized: true}
	w := &boundsWindow{rect: initial, hidden: true}
	if saved.restore(w, screens, false) || w.moved || w.maximized {
		t.Fatal("hidden startup must not present a window")
	}
	w.hidden = false
	if saved.restore(w, nil, false) || w.moved || w.maximized {
		t.Fatal("wait for Wails screen cache")
	}
	if !saved.restore(w, screens, false) || w.rect != normal || !w.maximized {
		t.Fatal("secondary screen or restore order", w)
	}
	for _, r := range []application.Rect{
		normal, // secondary display was removed
		{X: 100, Y: 11, Width: 1024, Height: 700}, // title covered by the menu bar
		{X: 80, Y: 90, Width: 879, Height: 620},
		{X: 80, Y: 90, Width: 1080, Height: 599},
		{},
	} {
		w = &boundsWindow{rect: initial}
		saved.Normal = r
		if !saved.restore(w, screens[:1], false) || w.moved || w.rect != initial || !w.maximized {
			t.Fatal("expected default size under maximized window", r, w)
		}
	}
}

func TestWindowBoundsPreserveNormal(t *testing.T) {
	w := &boundsWindow{rect: application.Rect{X: 25, Y: 37, Width: 1320, Height: 720}}
	saved := windowBounds{}.capture(w, false)
	normal := w.rect
	w.maximized = true
	w.rect = application.Rect{Width: 1920, Height: 1080}
	saved = saved.capture(w, false)
	if !saved.Maximized || saved.Normal != normal {
		t.Fatal("maximized bounds became normal", saved)
	}
	w.maximized = false
	for _, flag := range []*bool{&w.minimized, &w.fullscreen, &w.hidden} {
		*flag = true
		if next := saved.capture(w, false); next != saved {
			t.Fatal("transient state replaced saved frame", next)
		}
		*flag = false
	}
	w.rect = normal
	w.rect.X = 140
	if next := saved.capture(w, false); next.Maximized || next.Normal != w.rect {
		t.Fatal("restored window did not follow new bounds", next)
	}
}

func TestWindowBoundsNoPosition(t *testing.T) {
	screens := []*application.Screen{{Bounds: application.Rect{Width: 1600, Height: 1000}}}
	saved := windowBounds{Normal: application.Rect{X: -1500, Y: 100, Width: 1040, Height: 680}}
	w := &boundsWindow{}
	if !saved.restore(w, screens, true) || w.moved || w.centered || w.rect.Width != 1040 || w.rect.Height != 680 {
		t.Fatal("compositor must choose position", w)
	}
	w.rect.X, w.rect.Y = 20, 124
	saved = saved.capture(w, true)
	if !saved.SizeOnly || saved.Normal.X != 0 || saved.Normal.Y != 0 {
		t.Fatal("retained unreliable position", saved)
	}
	if !saved.restore(w, screens, false) || w.moved || !w.centered {
		t.Fatal("expected centered placement on return to X11")
	}
	if runtime.GOOS == "linux" {
		t.Setenv("GDK_BACKEND", "")
		t.Setenv("WAYLAND_DISPLAY", "wayland-1")
		if !waylandWindow() {
			t.Fatal("missed Wayland display")
		}
		t.Setenv("GDK_BACKEND", "x11")
		if waylandWindow() {
			t.Fatal("explicit X11 must allow positioning")
		}
	}
}

func TestWindowBoundsPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dsh-go", "window.json")
	if readWindowBounds(path) != (windowBounds{}) {
		t.Fatal("missing state")
	}
	if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
		t.Fatal("read created state")
	}
	saved := windowBounds{Normal: application.Rect{X: -1500, Y: 22, Width: 920, Height: 820}, Maximized: true}
	for range 2 {
		if err := saved.write(path); err != nil {
			t.Fatal(err)
		}
		if got := readWindowBounds(path); got != saved {
			t.Fatal("lost placement", got)
		}
		saved.Maximized = false
	}
	if runtime.GOOS != "windows" {
		for _, p := range []string{path, filepath.Dir(path)} {
			stat, err := os.Stat(p)
			if err != nil || stat.Mode().Perm()&0077 != 0 {
				t.Fatal("public state", err)
			}
		}
	}
	if err := os.WriteFile(path, []byte(`{"maximized":true,"normal":{"X":"bad"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if readWindowBounds(path) != (windowBounds{}) {
		t.Fatal("used partially decoded settings")
	}
}

func TestWindowBoundsX11Coordinates(t *testing.T) {
	var sm application.ScreenManager
	display := application.Rect{Width: 3200, Height: 2000}
	if err := sm.LayoutScreens([]*application.Screen{{
		IsPrimary: true, ScaleFactor: 2, Bounds: display, PhysicalBounds: display, WorkArea: display, PhysicalWorkArea: display,
	}}); err != nil {
		t.Fatal(err)
	}
	raw := &boundsWindow{rect: application.Rect{X: 2400, Y: 200, Width: 980, Height: 708}}
	window := x11Window{raw, &sm}
	saved := windowBounds{}.capture(window, false)
	if saved.Normal != (application.Rect{X: 1200, Y: 100, Width: 980, Height: 708}) {
		t.Fatal("position is in pixels but size is not", saved)
	}
	original := raw.rect
	raw.rect = application.Rect{}
	if !saved.restore(window, sm.GetAll(), false) || raw.rect != original {
		t.Fatal("DIP round trip", raw)
	}
}
