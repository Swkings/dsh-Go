package desktop

import (
	"crypto/rand"
	"encoding/json"
	"slices"
	"sync"

	"github.com/Swkings/dsh-Go/internal/share"
	"github.com/Swkings/dsh-Go/internal/vault"
)

// Only the outstanding choices follow a draft into a created session.
// Credentials and provider configuration stay on the Host.
type ChatSetup struct {
	Preset          string `json:"preset,omitempty"`
	Permission      string `json:"permission,omitempty"`
	Provider        string `json:"provider,omitempty"`
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
}

type DraftText struct {
	ID    string     `json:"id"`
	Text  string     `json:"text"`
	Setup *ChatSetup `json:"setup,omitempty"`
}

type DraftPage struct {
	Scope string      `json:"scope"`
	Texts []DraftText `json:"texts"`
}

type savedDraft struct {
	Owner string `json:"owner"`
	DraftText
}

type draftScope struct{ owner, key string }

func newDraftScope(owner string) draftScope {
	if owner == "" {
		return draftScope{}
	}
	return draftScope{owner, rand.Text()}
}

type drafts struct {
	mu    sync.Mutex
	store vault.Store
}

func (d *drafts) read() ([]savedDraft, error) {
	data, err := d.store.Read()
	if err != nil || data == nil {
		return nil, err
	}
	var rows []savedDraft
	if json.Unmarshal(data, &rows) != nil {
		return nil, vault.ErrInvalid
	}
	return rows, nil
}

// A session ID (in particular the empty new-chat ID) is local to a Host.
// The wire carries only a per-connection handle, never a caller-selected owner.
func (s *Service) draftTarget() draftScope {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.activeLocked(); err != nil {
		return draftScope{}
	}
	return s.draftScope
}

func (s *Service) LoadDrafts() (DraftPage, error) {
	target := s.draftTarget()
	page := DraftPage{Scope: target.key, Texts: []DraftText{}}
	if target.key == "" {
		return page, nil
	}
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	rows, err := s.drafts.read()
	if err != nil {
		return DraftPage{}, err
	}
	if target != s.draftTarget() {
		return DraftPage{}, errDisconnected
	}
	for _, row := range rows {
		if row.Owner == target.owner && !share.ContainsSocialInvite(row.Text) {
			page.Texts = append(page.Texts, row.DraftText)
		}
	}
	return page, nil
}

func (s *Service) SaveDrafts(scope string, changes []DraftText) error {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	target := s.draftTarget()
	if scope == "" || target.key != scope {
		return errDisconnected
	}
	rows, err := s.drafts.read()
	if err != nil {
		return err
	}
	// Preserve the original client's ordering, including edits of older drafts.
	dirty := false
	for _, change := range changes {
		n := len(rows)
		rows = slices.DeleteFunc(rows, func(row savedDraft) bool { return row.Owner == target.owner && row.ID == change.ID })
		dirty = dirty || n != len(rows)
		if share.ContainsSocialInvite(change.Text) {
			change.Text = ""
		}
		if change.Text != "" || change.Setup != nil {
			rows = append(rows, savedDraft{target.owner, change})
			dirty = true
		}
	}
	if !dirty {
		return nil
	}
	const limit = 30
	if len(rows) > limit {
		rows = rows[len(rows)-limit:]
	}
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return s.drafts.store.Write(data)
}
