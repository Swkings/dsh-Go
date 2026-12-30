package mobile

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestHomeShortcutDelivery(t *testing.T) {
	var launch shortcutLaunch
	var scripts []string
	ready := func(s string) { scripts = append(scripts, s) }
	launch.open("new")
	launch.open("voice")
	launch.ready(ready)
	launch.ready(ready)
	if len(scripts) != 1 || !strings.Contains(scripts[0], `window.dshHomeShortcut = "voice"`) {
		t.Fatal("cold action did not coalesce")
	}
	for _, action := range []string{"", "chat.", "chat.private", `new";alert(1)`, "chat." + strings.Repeat("'", 64), "voice?start=1"} {
		launch.open(action)
	}
	launch.open("new")
	key := "chat." + strings.Repeat("a7", 32)
	launch.open(key)
	if len(scripts) != 3 || !strings.Contains(scripts[1], `"new"`) || !strings.Contains(scripts[2], key) {
		t.Fatal("unexpected warm actions")
	}
	for _, script := range scripts {
		if !strings.Contains(script, `location.href === "wails://localhost/"`) || !strings.Contains(script, `new Event("dsh:home-shortcut")`) {
			t.Fatal("action was not confined to the Wails shell")
		}
	}
}

func TestHomeShortcutAtStartup(t *testing.T) {
	for range 100 {
		var launch shortcutLaunch
		var sent atomic.Int32
		var workers sync.WaitGroup
		workers.Go(func() { launch.open("voice") })
		workers.Go(func() { launch.ready(func(string) { sent.Add(1) }) })
		workers.Wait()
		if sent.Load() != 1 {
			t.Fatal("lost or duplicated launch")
		}
	}
}
