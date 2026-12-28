package share

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"
)

const hostedUndoWindow = 4 * time.Second

// Delete records the confirmation before handing the countdown to the native
// process. The same absolute deadline applies after a WebView or app restart.
func (h *Hosted) Delete(id string, confirmed bool) (HostedItem, error) {
	if !confirmed {
		return HostedItem{}, review
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	i, err := h.findLocked(id)
	if err != nil {
		return HostedItem{}, err
	}
	if h.records[i].DeleteAt != 0 {
		return HostedItem{}, hostedBusy
	}
	next := slices.Clone(h.records)
	next[i].DeleteAt = time.Now().Add(hostedUndoWindow).UnixMilli()
	next[i].DeleteError = ""
	if err := h.saveLocked(next); err != nil {
		if next[i].Saved {
			return HostedItem{}, err
		}
		// An upload whose receipt never reached the vault must still be
		// revocable in the session that holds the only copy of the token.
		h.records = next
	}
	h.scheduleLocked(i)
	return h.records[i].HostedItem, nil
}

func (h *Hosted) UndoDelete(id string, deleteAt int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	i, err := h.findLocked(id)
	if err != nil {
		return err
	}
	r := &h.records[i]
	if r.DeleteAt != deleteAt || deleteAt <= time.Now().UnixMilli() {
		return hostedBusy
	}
	r.cancel()
	r.cancel = nil
	r.DeleteAt = 0
	if h.saveLocked(h.records) != nil {
		// The old vault still contains the confirmation. Keep this session's
		// undo and let reopening history retry the local write.
		r.Saved = false
		return errors.New("hosted/undo-local")
	}
	return nil
}

func (h *Hosted) scheduleLocked(i int) {
	record := h.records[i]
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(time.Until(time.UnixMilli(record.DeleteAt)), func() {
		defer cancel()
		h.commitDelete(ctx, record)
	})
	h.records[i].cancel = func() {
		timer.Stop()
		cancel()
	}
}

func (h *Hosted) commitDelete(ctx context.Context, record hostedRecord) {
	// Serialize dispatch with an undo that acquired the lock before expiry.
	h.mu.Lock()
	cancelled := ctx.Err() != nil
	h.mu.Unlock()
	if cancelled {
		return
	}
	_, err := h.request(ctx, http.MethodDelete, "/"+record.ID, nil, record.DeleteToken)
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	// Other uploads and deletions can move the original row during HTTP.
	i := slices.IndexFunc(h.records, func(r hostedRecord) bool {
		return r.ID == record.ID && r.DeleteToken == record.DeleteToken && r.DeleteAt == record.DeleteAt
	})
	if i < 0 {
		return
	}
	r := &h.records[i]
	r.cancel = nil
	r.DeleteAt = 0
	if err != nil {
		r.DeleteError = err.Error()
		if h.saveLocked(h.records) != nil {
			r.Saved = false
		}
		return
	}
	if h.saveLocked(slices.Delete(slices.Clone(h.records), i, i+1)) != nil {
		r.DeleteError = "hosted/deleted-local"
	}
}

// Close leaves confirmed rows in the vault, including requests whose receipt
// was lost during shutdown. DELETE also succeeds for an already gone link.
func (h *Hosted) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for _, r := range h.records {
		if r.cancel != nil {
			r.cancel()
		}
	}
}
