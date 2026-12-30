package desktop

import (
	"time"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

func (s *Service) ChatActivityStatus() (string, error) {
	return mobile.ChatActivityStatus()
}

// Pending requests take priority over the newest running root. Use the ID
// to break timestamp ties so unordered Host list reads cannot swap targets.
func (f *alertFeed) activity() mobile.ChatActivity {
	if !f.prefs.Live {
		return mobile.ChatActivity{}
	}
	var root, kind string
	var requests int
	var order uint64
	distinct := make(map[string]bool)
	for _, item := range f.items {
		if !item.pending() {
			continue
		}
		requests++
		if _, running := f.running[item.root]; !running {
			distinct[item.root] = true
		}
		if root == "" || item.order < order {
			root, kind, order = item.root, item.kind, item.order
		}
	}
	count := len(f.running)
	if root != "" {
		count = max(requests, count+len(distinct))
	} else {
		kind = "running"
		for id, start := range f.running {
			if root == "" || start > f.running[root] || (start == f.running[root] && id < root) {
				root = id
			}
		}
	}
	if root == "" {
		return mobile.ChatActivity{}
	}
	return mobile.ChatActivity{
		Kind:  kind,
		Key:   alertDigest(f.owner, root) + alertDigest("live", root),
		Since: f.running[root],
		Extra: min(99, count-1),
	}
}

func (a *chatAlerts) updateActivity(f *alertFeed, resumed bool) {
	next := f.activity()
	if next == f.live && (!resumed || next.Kind == "") {
		return
	}
	if err := a.live(next); err != nil {
		f.failed = true
		return
	}
	f.live = next
}

func (f *alertFeed) start(id string, since int64) {
	if f.running == nil {
		f.running = make(map[string]int64)
	}
	if since <= 0 {
		if _, ok := f.running[id]; ok {
			return
		}
		since = time.Now().UnixMilli()
	}
	f.running[id] = since
}
