package mobile

import (
	"encoding/hex"
	"strings"
	"sync"
)

type HomeShortcut struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Only the last Home Screen action before WebView readiness is relevant.
// A shortcut never carries a URL, a Host address, or a raw chat ID into JS.
type shortcutLaunch struct {
	mu      sync.Mutex
	pending string
	execJS  func(string)
}

func (s *shortcutLaunch) open(action string) {
	if action != "new" && action != "voice" {
		digest, ok := strings.CutPrefix(action, "chat.")
		if !ok || len(digest) != 64 {
			return
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = action
	s.flush()
}

func (s *shortcutLaunch) ready(execJS func(string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.execJS = execJS
	s.flush()
}

func (s *shortcutLaunch) flush() {
	if s.pending != "" && s.execJS != nil {
		s.execJS(`if (location.href === "wails://localhost/") {
            window.dshHomeShortcut = "` + s.pending + `"
            window.dispatchEvent(new Event("dsh:home-shortcut"))
        }`)
		s.pending = ""
	}
}

var shortcuts shortcutLaunch

func ShortcutReady(execJS func(string)) { shortcuts.ready(execJS) }
