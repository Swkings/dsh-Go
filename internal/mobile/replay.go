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
	OnUnload func()
	notify   func()
	closed   bool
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

// A WebView navigation ends ownership of the drafts kept in that page.
// A background transition only withdraws the current unaccepted offer.
func leaveReplayPage() {
	replayInbox.Lock()
	page := replayInbox.page
	replayInbox.page = nil
	clearReplay()
	replayInbox.Unlock()
	if page != nil && page.OnUnload != nil {
		page.OnUnload()
	}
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

func attachmentOffer(id string) bool {
	return strings.HasPrefix(id, "photos:") || strings.HasPrefix(id, "documents:") || strings.HasPrefix(id, "mixed:")
}

// A provider can still be returning the mixed batch's MIME types when the
// dialog closes. At that point the service has no OpenedFile to close yet.
func (p *ReplayPage) CancelAttachments(id string) {
	if !attachmentOffer(id) {
		return
	}
	replayInbox.Lock()
	current := replayInbox.page == p && replayInbox.id == id
	if current {
		clearReplay()
	}
	replayInbox.Unlock()
	if current {
		_, _ = resolveReplay(id, false)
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
	attachments := attachmentOffer(id)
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
		switch {
		case strings.HasPrefix(f.batch.id, "mixed:"):
			if len(raw) < 2 || int(raw[0])+int(raw[1]) < 2 {
				return errors.New("share/read")
			}
			f.PhotoCount, f.DocumentCount = int(raw[0]), int(raw[1])
			raw = raw[2:]
		default:
			if len(raw) == 0 || raw[0] == 0 {
				return errors.New("share/read")
			}
			if strings.HasPrefix(f.batch.id, "documents:") {
				f.DocumentCount = int(raw[0])
			} else {
				f.PhotoCount = int(raw[0])
			}
			raw = raw[1:]
		}
		if f.PhotoCount+f.DocumentCount > 9 {
			return errors.New("share/too-many")
		}
		if f.DocumentCount != 0 {
			f.batch.cache = exportCache()
		}
	}
	f.Text = strings.TrimSpace(string(raw))
	if f.batch != nil && f.Text == "" {
		return nil
	}
	return ValidateSharedText(f.Text)
}

// ValidateSharedText checks native share text before it can enter the WebView.
func ValidateSharedText(text string) error {
	if text == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return errors.New("share/invalid")
	}
	if privacy.Sensitive(text) || share.ContainsSocialInvite(text) {
		return errors.New("share/private")
	}
	return nil
}
