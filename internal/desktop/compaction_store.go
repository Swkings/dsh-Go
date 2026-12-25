package desktop

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

var errCompactionStorage = errors.New("dsh/compaction-storage")

type compactionAttempt struct {
	RequestID   string `json:"requestId"`
	UpdatedAt   int64  `json:"updatedAt"`
	State       string `json:"state"`
	OperationID string `json:"operationId,omitempty"`
}

// Only the original acceptance timestamp counts. A restarted Host may no
// longer remember a request ID by the time a client reconnects.
func (a compactionAttempt) recoverable(now time.Time) bool {
	age := now.UnixMilli() - a.UpdatedAt
	return a.State == "accepted" && a.OperationID == "" && a.RequestID != "" && age >= 0 && age <= 120000
}

type compactions struct {
	mu      sync.Mutex
	store   vault.Store
	pending map[string]compactionAttempt
	unsaved bool
	flights map[string]*compactionFlight
}

func (h *compactions) load() error {
	if h.pending != nil {
		return nil
	}
	raw, err := h.store.Read()
	rows := make(map[string]compactionAttempt)
	if err != nil || raw != nil && (json.Unmarshal(raw, &rows) != nil || rows == nil) {
		return errCompactionStorage
	}
	h.pending = rows
	return nil
}

func (h *compactions) save() error {
	if len(h.pending) == 0 {
		h.unsaved = false
		return h.store.Delete()
	}
	data, err := json.Marshal(h.pending)
	if err != nil || h.store.Write(data) != nil {
		return errCompactionStorage
	}
	h.unsaved = false
	return nil
}

// A local cleanup failure must neither erase the confirmed outcome nor allow
// the next click to submit another operation over an unremoved record.
func (h *compactions) finish(key string) {
	previous := h.pending[key]
	delete(h.pending, key)
	if h.save() != nil {
		previous.State = "interrupted"
		h.pending[key] = previous
	}
}
