package mobile

import (
	"errors"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/privacy"

	"github.com/Swkings/dsh-Go/internal/share"
)

const replayFileLimit = 4 << 20

// Only a native document grant can create an offer. Cold launches can precede
// the Wails service and its WebView, so notifications carry no payload and the
// current page explicitly pulls the last, still unclaimed ticket.
var replayInbox struct {
	sync.Mutex
	id      string
	claimed bool
	revoke  chan struct{}
	page    *ReplayPage
}

// Profiles and shared text still need explicit review. A later file or
// withdrawal invalidates both without retaining any document in the inbox.
type OpenedFile struct {
	PhotoCount, DocumentCount int
	batch                     *sharedAttachments
	Replay                    *share.Replay
	Profile                   *share.Profile
	Text                      string
	Revoked                   <-chan struct{}
}

func (f *OpenedFile) Current() bool {
	select {
	case <-f.Revoked:
		return false
	default:
		return true
	}
}

func clearReplay() {
	if replayInbox.revoke != nil {
		close(replayInbox.revoke)
		replayInbox.revoke = nil
	}
	replayInbox.id = ""
}

type ReplayPage struct {
	notify func()
	closed bool
}

var errReplayStale = errors.New("share/stale")

func offerReplay(id string)    { replaceReplay("", id) }
func withdrawReplay(id string) { replaceReplay(id, "") }

func replaceReplay(owner, next string) {
	replayInbox.Lock()
	if owner != "" && replayInbox.id != owner || replayInbox.id == next {
		replayInbox.Unlock()
		return
	}
	clearReplay()
	replayInbox.id, replayInbox.claimed = next, false
	var signal func()
	if p := replayInbox.page; p != nil {
		signal = p.notify
	}
	replayInbox.Unlock()
	if signal != nil {
		signal()
	}
}

func (p *ReplayPage) Pending(notify func()) string {
	replayInbox.Lock()
	defer replayInbox.Unlock()
	if p.closed {
		return ""
	}
	p.notify = notify
	replayInbox.page = p
	if replayInbox.claimed {
		return ""
	}
	return replayInbox.id
}

func (p *ReplayPage) Close() {
	replayInbox.Lock()
	p.closed = true
	var cancel string
	if replayInbox.page == p {
		if !replayInbox.claimed {
			cancel = replayInbox.id
		}
		replayInbox.page = nil
		clearReplay()
	}
	replayInbox.Unlock()
	if cancel != "" {
		_, _ = resolveReplay(cancel, false)
	}
}

func (p *ReplayPage) Resolve(id string, accept bool) (*OpenedFile, error) {
	return p.resolve(id, accept, resolveReplay)
}

func (p *ReplayPage) resolve(id string, accept bool, read func(string, bool) ([]byte, error)) (*OpenedFile, error) {
	replayInbox.Lock()
	if id == "" || replayInbox.page != p || replayInbox.id != id || replayInbox.claimed {
		replayInbox.Unlock()
		return nil, errReplayStale
	}
	replayInbox.claimed = true
	replayInbox.Unlock()
	attachments := strings.HasPrefix(id, "photos:") || strings.HasPrefix(id, "documents:")
	keep := false
	if accept && attachments {
		defer func() {
			if !keep {
				_, _ = read(id, false)
			}
		}()
	}
	raw, err := read(id, accept)
	var result *OpenedFile
	if accept && err == nil {
		result = new(OpenedFile)
		if attachments || strings.HasPrefix(id, "text:") {
			if attachments {
				result.batch = &sharedAttachments{id: id, read: read}
			}
			err = result.readShare(raw)
		} else {
			result.Replay, result.Profile, err = share.DecodeDocument(raw)
		}
	}
	replayInbox.Lock()
	defer replayInbox.Unlock()
	// A newer grant, owner change or revocation while the provider was
	// reading must not publish an earlier document in the current page.
	if replayInbox.page != p || replayInbox.id != id {
		return nil, errReplayStale
	}
	if err != nil || !accept {
		clearReplay()
		return nil, err
	}
	if result.Replay != nil {
		clearReplay()
	} else {
		replayInbox.revoke = make(chan struct{})
		result.Revoked = replayInbox.revoke
	}
	keep = true
	return result, nil
}

func (f *OpenedFile) readShare(raw []byte) error {
	if f.batch != nil {
		if len(raw) == 0 || raw[0] == 0 {
			return errors.New("share/read")
		}
		if raw[0] > 9 {
			return errors.New("share/too-many")
		}
		if strings.HasPrefix(f.batch.id, "documents:") {
			f.DocumentCount = int(raw[0])
			f.batch.cache = exportCache()
		} else {
			f.PhotoCount = int(raw[0])
		}
		raw = raw[1:]
	}
	f.Text = strings.TrimSpace(string(raw))
	if (f.batch == nil && f.Text == "") || !utf8.ValidString(f.Text) || strings.ContainsRune(f.Text, 0) {
		return errors.New("share/invalid")
	}
	if privacy.Sensitive(f.Text) || share.ContainsSocialInvite(f.Text) {
		return errors.New("share/private")
	}
	return nil
}
