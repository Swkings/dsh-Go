package share

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

// HostedItem is the only representation of a published link exposed to the WebView.
// The decryption key and revocation token never leave the native process together.
type HostedItem struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	TTL       string `json:"ttl"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
	Saved     bool   `json:"saved"`
}

type hostedRecord struct {
	HostedItem
	Key         string `json:"key"`
	DeleteToken string `json:"deleteToken"`
}

type Hosted struct {
	mu         sync.Mutex
	store      vault.Store
	transport  http.RoundTripper
	records    []hostedRecord
	publishing bool
	deleting   map[string]bool
}

var hostedBusy = errors.New("hosted/busy")

func (h *Hosted) loadLocked() error {
	if h.records != nil {
		return nil
	}
	if h.store == nil {
		h.store = vault.Record("hosted-links-v1")
	}
	data, err := h.store.Read()
	if err != nil {
		return err
	}
	records := []hostedRecord{}
	if data != nil {
		if json.Unmarshal(data, &records) != nil || records == nil {
			return vault.ErrInvalid
		}
		for i, r := range records {
			key, err := base64.RawURLEncoding.Strict().DecodeString(r.Key)
			if !hostedID.MatchString(r.ID) || !hostedToken.MatchString(r.DeleteToken) || err != nil || len(key) != 32 {
				return vault.ErrInvalid
			}
			records[i].Saved = true
		}
	}
	cutoff := time.Now().Add(-30 * 24 * time.Hour).UnixMilli()
	h.records = slices.DeleteFunc(records, func(r hostedRecord) bool { return r.ExpiresAt != 0 && r.ExpiresAt < cutoff })
	return nil
}

func (h *Hosted) saveLocked(records []hostedRecord) error {
	data, err := json.Marshal(records)
	if err != nil {
		return vault.ErrInvalid
	}
	if err := h.store.Write(data); err != nil {
		return err
	}
	for i := range records {
		records[i].Saved = true
	}
	h.records = records
	return nil
}

func (h *Hosted) Links() ([]HostedItem, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.loadLocked(); err != nil {
		return nil, err
	}
	// A post-upload keychain failure leaves the only working revocation token
	// in memory. Reopening history retries local persistence, never the upload.
	if slices.ContainsFunc(h.records, func(r hostedRecord) bool { return !r.Saved }) {
		_ = h.saveLocked(h.records)
	}
	items := make([]HostedItem, len(h.records))
	for i, r := range h.records {
		items[i] = r.HostedItem
	}
	return items, nil
}

func (h *Hosted) beginPublish() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.publishing {
		return hostedBusy
	}
	if err := h.loadLocked(); err != nil {
		return err
	}
	// A read of a missing record alone cannot tell if secure storage works.
	if err := h.saveLocked(h.records); err != nil {
		return err
	}
	h.publishing = true
	return nil
}

func (h *Hosted) Publish(ctx context.Context, draft Draft, ttl string, confirmed bool) (HostedItem, error) {
	if !confirmed || ttl != "7d" && ttl != "30d" && ttl != "forever" {
		return HostedItem{}, review
	}
	file, err := Encode(draft)
	if err != nil {
		return HostedItem{}, err
	}
	if raw, _ := json.Marshal(draft); hostedURL.Match(raw) {
		return HostedItem{}, review
	}
	if err := h.beginPublish(); err != nil {
		return HostedItem{}, err
	}
	record, err := h.upload(ctx, file, draft.Title, ttl)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.publishing = false
	if err != nil {
		return HostedItem{}, err
	}
	h.records = append([]hostedRecord{record}, h.records...)
	// The link is live even when the vault stops accepting writes. The UI
	// must offer copy and delete in this session instead of creating a duplicate.
	if err := h.saveLocked(h.records); err != nil {
		return record.HostedItem, nil
	}
	return h.records[0].HostedItem, nil
}

func (h *Hosted) lookup(id string, deleting bool) (hostedRecord, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.loadLocked(); err != nil {
		return hostedRecord{}, err
	}
	if h.deleting[id] {
		return hostedRecord{}, hostedBusy
	}
	for _, record := range h.records {
		if record.ID == id {
			if deleting {
				if h.deleting == nil {
					h.deleting = map[string]bool{}
				}
				h.deleting[id] = true
			} else if record.ExpiresAt != 0 && record.ExpiresAt <= time.Now().UnixMilli() {
				return hostedRecord{}, hostedGone
			}
			return record, nil
		}
	}
	return hostedRecord{}, hostedGone
}

func (h *Hosted) URL(id string) (string, error) {
	record, err := h.lookup(id, false)
	if err != nil {
		return "", err
	}
	return hostedOrigin + "/c/" + record.ID + "#k=" + record.Key, nil
}

func (h *Hosted) Open(ctx context.Context, id string) (*Replay, error) {
	record, err := h.lookup(id, false)
	if err != nil {
		return nil, err
	}
	return h.download(ctx, record.ID, record.Key)
}

func (h *Hosted) Delete(ctx context.Context, id string) error {
	record, err := h.lookup(id, true)
	if err != nil {
		return err
	}
	_, err = h.request(ctx, http.MethodDelete, "/"+record.ID, nil, record.DeleteToken)
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.deleting, id)
	if err != nil {
		return err
	}
	left := slices.DeleteFunc(slices.Clone(h.records), func(r hostedRecord) bool { return r.ID == record.ID })
	if err := h.saveLocked(left); err != nil {
		return errors.New("hosted/deleted-local")
	}
	return nil
}
