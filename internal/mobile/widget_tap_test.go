package mobile

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestWidgetTap(t *testing.T) {
	var launch widgetLaunch
	first, second := 0, 0
	launch.open()
	launch.open()
	launch.ready(func() { first++ })
	launch.ready(func() { second++ })
	if first != 1 || second != 0 {
		t.Fatal("cold launch must deliver once, even if Wails announces readiness twice")
	}
	launch.open()
	launch.open()
	if first != 1 || second != 2 {
		t.Fatal("warm launch did not use the current window")
	}
}

func TestWidgetTapAtStartup(t *testing.T) {
	for range 100 {
		var launch widgetLaunch
		var sent atomic.Int32
		var workers sync.WaitGroup
		workers.Go(launch.open)
		workers.Go(func() { launch.ready(func() { sent.Add(1) }) })
		workers.Wait()
		if sent.Load() != 1 {
			t.Fatal("lost or repeated a tap racing startup")
		}
	}
}
