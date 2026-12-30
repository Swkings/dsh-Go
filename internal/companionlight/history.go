package companionlight

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/Swkings/dsh-Go/internal/vault"
)

const keepLines = 80

var ErrChanged = errors.New("companion-light/changed")

// Archive owns one encrypted vault record. The service serializes reads,
// edits and deletion; a network response may arrive after a newer edit.
type Archive struct {
	Store vault.Store
}

type History struct {
	Revision string `json:"revision"`
	Mind     Mind   `json:"mind"`
	Lines    []Line `json:"lines"`
	Draft    string `json:"draft"`
}

func (History) String() string     { return "companionlight.History" }
func (h History) GoString() string { return h.String() }

// Only the vault record includes the key. History may cross the UI boundary.
type historyRecord struct {
	Version int `json:"v"`
	History
	Key string `json:"key,omitempty"`
}

func sameService(a, b Mind) bool {
	from, err := a.Endpoint()
	to, other := b.Endpoint()
	return err == nil && other == nil && a.API == b.API && from == to
}

func (h *History) Configure(m Mind, clearKey bool) error {
	m.BaseURL = strings.TrimSpace(m.BaseURL)
	m.Model = strings.TrimSpace(m.Model)
	m.APIKey = strings.TrimSpace(m.APIKey)
	if clearKey {
		m.APIKey = ""
	} else if sameService(h.Mind, m) {
		if m.APIKey == "" {
			m.APIKey = h.Mind.APIKey
		}
	} else if m.APIKey == h.Mind.APIKey {
		// A copied Mind is not evidence of a new key for another service.
		m.APIKey = ""
	}
	if err := m.Validate(); err != nil && err != ErrNoKey {
		return err
	}
	h.Mind = m
	return nil
}

func retained(lines []Line) []Line {
	if lines == nil {
		return []Line{}
	}
	if len(lines) > keepLines {
		return slices.Clone(lines[len(lines)-keepLines:])
	}
	return lines
}

// A failed send leaves the draft intact and adds no context for the next turn.
func (h *History) Complete(user, reply string) error {
	if strings.TrimSpace(user) == "" || strings.TrimSpace(reply) == "" {
		return ErrInvalid
	}
	h.Lines = retained(append(h.Lines, Line{Role: "user", Text: user}, Line{Role: "assistant", Text: reply}))
	h.Draft = ""
	return nil
}

func (h *History) valid() bool {
	if err := h.Mind.Validate(); err != nil && err != ErrNoKey {
		return false
	}
	if len(h.Lines)%2 != 0 {
		return false
	}
	for i, line := range h.Lines {
		if i%2 == 0 && line.Role != "user" || i%2 == 1 && line.Role != "assistant" || strings.TrimSpace(line.Text) == "" {
			return false
		}
	}
	return true
}

func (a Archive) Load() (*History, error) {
	data, err := a.Store.Read()
	if err != nil {
		return nil, vaultError(err)
	}
	if data == nil {
		return &History{Mind: DeepSeek(), Lines: []Line{}}, nil
	}
	var record historyRecord
	if json.Unmarshal(data, &record) != nil || record.Version != 1 || record.Revision == "" {
		return nil, vault.ErrInvalid
	}
	record.Mind.APIKey = record.Key
	if !record.valid() {
		return nil, vault.ErrInvalid
	}
	record.Lines = retained(record.Lines)
	return &record.History, nil
}

func (a Archive) Save(ctx context.Context, h *History) error {
	old, err := a.Load()
	if err != nil {
		return err
	}
	if old.Revision != h.Revision {
		return ErrChanged
	}
	key := strings.TrimSpace(h.Mind.APIKey)
	if !h.valid() || key != "" && key == old.Mind.APIKey && !sameService(old.Mind, h.Mind) {
		return ErrInvalid
	}
	record := historyRecord{Version: 1, History: *h, Key: key}
	record.Mind.APIKey = key
	record.Lines = retained(record.Lines)
	record.Revision = rand.Text()
	data, err := json.Marshal(record)
	if err != nil {
		return vault.ErrInvalid
	}
	// The revision read may wait on a native vault while the user cancels.
	// Once Write begins it is not cancellable, so still verify its receipt.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.Store.Write(data); err != nil {
		return vaultError(err)
	}
	stored, err := a.Store.Read()
	if err != nil || !bytes.Equal(data, stored) {
		return vault.ErrUnavailable
	}
	*h = record.History
	return nil
}

func (a Archive) Forget() error {
	if err := a.Store.Delete(); err != nil {
		return vaultError(err)
	}
	if data, err := a.Store.Read(); err != nil || data != nil {
		return vault.ErrUnavailable
	}
	return nil
}

func vaultError(err error) error {
	if errors.Is(err, vault.ErrInvalid) {
		return vault.ErrInvalid
	}
	return vault.ErrUnavailable
}
