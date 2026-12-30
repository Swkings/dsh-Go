package desktop

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/mobile"
)

type ChatAlertPrefs struct {
	Enabled     bool `json:"enabled"`
	Completed   bool `json:"completed"`
	Failed      bool `json:"failed"`
	Approval    bool `json:"approval"`
	Question    bool `json:"question"`
	Live        bool `json:"live"`
	Inactive    bool `json:"inactive,omitempty"`    // Transient blur before the WebView reports visibility.
	RefreshLive bool `json:"refreshLive,omitempty"` // A system sheet may grant access without hiding the app.
}

func (p ChatAlertPrefs) allows(kind string) bool {
	switch kind {
	case "completed":
		return p.Completed
	case "failed", "stopped":
		return p.Failed
	case "approval":
		return p.Approval
	case "question":
		return p.Question
	}
	return false
}

type alertSource interface {
	WatchChatActivity(context.Context, <-chan bool, func(dsh.ChatAlert)) error
}

type chatAlerts struct {
	mu         sync.Mutex
	post       func(string, string, bool) error
	dismiss    func(string)
	clearAll   func()
	emit       func(string, any)
	permission func(bool) (string, error)
	listen     func(func(string))
	live       func(mobile.ChatActivity) error

	current   *alertFeed
	click     string
	listening bool
	swept     bool
}

type alertFeed struct {
	cancel            context.CancelFunc
	connection, owner string
	foreground        bool
	viewed            string
	prefs             ChatAlertPrefs
	items             map[string]*alertItem
	replayed          map[string]bool
	failed            bool
	running           map[string]int64
	progress          chan bool
	live              mobile.ChatActivity
	order             uint64
}

type alertItem struct {
	kind, root, occurrence string
	posted, banner, shown  bool
	buffered               time.Time
	order                  uint64
}

func (item *alertItem) pending() bool {
	return item.kind == "approval" || item.kind == "question"
}

func newChatAlerts(emit func(string, any)) *chatAlerts {
	a := &chatAlerts{emit: emit, post: mobile.PostChatAlert, dismiss: mobile.DismissChatAlert, clearAll: mobile.ClearChatAlerts,
		permission: mobile.ChatAlertPermission, listen: mobile.OnChatAlertClick, live: mobile.UpdateChatActivity}
	a.listen(a.clicked)
	return a
}

func (s *Service) ChatAlertPermission(request bool) (string, error) {
	if s.alerts == nil {
		return "unsupported", nil
	}
	return s.alerts.permission(request)
}

func (s *Service) SyncChatAlerts(connection string, foreground bool, viewed string, prefs ChatAlertPrefs) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.activeLocked()
	if err != nil || connection != strconv.FormatUint(s.connectionGeneration, 10) {
		return errDisconnected
	}
	if s.alerts == nil {
		return errors.New("notifications/unsupported")
	}
	return s.alerts.sync(c, connection, s.draftScope.owner, foreground, viewed, prefs)
}

func (a *chatAlerts) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopLocked()
	a.click = ""
}

func (a *chatAlerts) stopLocked() {
	if f := a.current; f != nil {
		f.cancel()
		a.current = nil
		a.clearAll()
		a.signal(f, "reset", "")
	}
}

// Only the first half identifies the conversation. The OS can restore a tap
// after process death without persisting a host address or a transcript ID.
func alertDigest(identity, value string) string {
	b := sha256.Sum256([]byte(identity + "\x00" + value))
	return hex.EncodeToString(b[:16])
}

func (a *chatAlerts) sweepLocked() {
	if !a.swept {
		// A killed process cannot withdraw resolved prompts. Preserve the
		// pending tap but rebuild the notification shade from live requests.
		a.clearAll()
		a.swept = true
	}
}

func (a *chatAlerts) sync(c alertSource, connection, owner string, foreground bool, viewed string, prefs ChatAlertPrefs) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sweepLocked()
	if !prefs.Enabled {
		a.stopLocked()
		return nil
	}
	f := a.current
	if f == nil {
		if owner == "" {
			owner = rand.Text()
		}
		ctx, cancel := context.WithCancel(context.Background())
		f = &alertFeed{cancel: cancel, connection: connection, owner: owner,
			progress: make(chan bool, 1),
			items:    make(map[string]*alertItem), replayed: make(map[string]bool)}
		f.progress <- prefs.Live
		a.current = f
		go func() {
			err := c.WatchChatActivity(ctx, f.progress, func(event dsh.ChatAlert) { a.receive(f, event) })
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.current == f && err != nil && ctx.Err() == nil {
				a.stopLocked()
				a.signal(f, "unavailable", "")
			}
		}()
	} else if f.prefs.Live != prefs.Live {
		// Only the latest preference matters. Toggling progress must never
		// restart the request watcher or replay outstanding approvals.
		select {
		case <-f.progress:
		default:
		}
		f.progress <- prefs.Live
	}
	previous := f.prefs
	resumed := !f.foreground && foreground
	background := f.foreground && !foreground
	f.foreground, f.viewed, f.prefs = foreground, viewed, prefs
	for id, item := range f.items {
		if !prefs.allows(item.kind) {
			a.withdraw(f, id, item)
			if !item.pending() {
				delete(f.items, id)
			}
			continue
		}
		if !item.buffered.IsZero() {
			if foreground && prefs.Inactive && viewed == item.root {
				continue
			}
			// A notification shade or an app switch can both start with blur.
			// Only a quick transition to the background confirms the latter.
			if background && time.Since(item.buffered) <= 3*time.Second {
				item.buffered = time.Time{}
				a.postSystem(f, id, item)
			} else {
				delete(f.items, id)
			}
		} else if foreground && viewed == item.root {
			a.withdraw(f, id, item)
			if !item.pending() {
				delete(f.items, id)
			}
		} else if !previous.allows(item.kind) {
			a.show(f, id, item)
		} else if background && (item.pending() || item.banner) {
			a.postSystem(f, id, item)
		}
	}
	a.updateActivity(f, resumed || prefs.RefreshLive)
	if foreground && f.failed {
		f.failed = false
		return errors.New("notifications/not-delivered")
	}
	return nil
}

func (a *chatAlerts) show(f *alertFeed, key string, item *alertItem) {
	if !f.foreground {
		a.postSystem(f, key, item)
	} else if f.viewed != item.root && !item.shown {
		item.banner, item.shown = true, true
		a.signal(f, item.kind, key)
	}
}

func (a *chatAlerts) signal(f *alertFeed, kind, key string) {
	a.emit("chat:alert", map[string]string{"connection": f.connection, "kind": kind, "key": key})
}

func (a *chatAlerts) withdraw(f *alertFeed, key string, item *alertItem) {
	if item.posted {
		a.dismiss(key)
		item.posted = false
	}
	if item.banner {
		a.signal(f, "gone", key)
		item.banner = false
	}
}

func (a *chatAlerts) postSystem(f *alertFeed, key string, item *alertItem) {
	if item.posted {
		return
	}
	if item.banner {
		a.signal(f, "gone", key)
		item.banner = false
	}
	if err := a.post(key, item.kind, item.shown); err != nil {
		f.failed = true
		return
	}
	item.posted, item.shown = true, true
}

func (a *chatAlerts) receive(f *alertFeed, event dsh.ChatAlert) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current != f {
		return
	}
	defer a.updateActivity(f, false)
	switch event.Kind {
	case "running":
		f.start(event.SessionID, event.Since)
		return
	case "idle":
		delete(f.running, event.SessionID)
		return
	case "reset":
		clear(f.running)
		// A disconnected mux has no authority over outstanding requests.
		// Remember which ones already rang so a replay can be posted silently.
		for key, item := range f.items {
			if item.pending() {
				a.withdraw(f, key, item)
				if item.shown {
					f.replayed[key[32:]] = true
				}
				delete(f.items, key)
			}
		}
		return
	}
	suffix := alertDigest(event.SessionID, event.ID)
	if event.Kind == "gone" {
		// The child may have disappeared from session/list by the time it closes.
		for key, item := range f.items {
			if key[32:] == suffix && item.occurrence == event.Request {
				a.withdraw(f, key, item)
				delete(f.items, key)
			}
		}
		return
	}
	root := event.RootID
	if root == "" {
		root = event.SessionID
	}
	key := alertDigest(f.owner, root) + suffix
	old := f.items[key]
	if old != nil && old.occurrence == event.Request {
		return
	}
	item := &alertItem{kind: event.Kind, root: root, occurrence: event.Request, shown: f.replayed[suffix]}
	delete(f.replayed, suffix)
	if old != nil {
		a.withdraw(f, key, old)
		item.shown = old.shown
	}
	if !item.pending() {
		if !f.prefs.allows(item.kind) {
			return
		}
		for prior, last := range f.items {
			if last.root == root && !last.pending() {
				a.withdraw(f, prior, last)
				delete(f.items, prior)
			}
		}
		if f.foreground && f.viewed == root {
			if !f.prefs.Inactive {
				return
			}
			item.buffered = time.Now()
		}
	}
	f.order++
	item.order = f.order
	f.items[key] = item
	if f.prefs.allows(item.kind) {
		a.show(f, key, item)
	}
}
