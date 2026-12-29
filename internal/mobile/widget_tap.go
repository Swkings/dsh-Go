package mobile

import "sync"

// A cold scene can receive its URL before Wails creates the window. Coalesce
// early taps and dispatch only the same fixed navigation as the Android card.
type widgetLaunch struct {
	mu      sync.Mutex
	pending bool
	send    func()
}

func (w *widgetLaunch) open() {
	w.mu.Lock()
	send := w.send
	w.pending = send == nil
	w.mu.Unlock()
	if send != nil {
		send()
	}
}

func (w *widgetLaunch) ready(send func()) {
	w.mu.Lock()
	pending := w.pending
	w.pending, w.send = false, send
	w.mu.Unlock()
	if pending {
		send()
	}
}

var widgetTap widgetLaunch

func WidgetReady(execJS func(string)) {
	widgetTap.ready(func() {
		execJS(`if (location.href === "wails://localhost/") {
            window.dshCompanionPending = true
            window.dispatchEvent(new Event("dsh:open-companion"))
        }`)
	})
}
