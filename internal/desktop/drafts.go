package desktop

import (
	"bytes"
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
	Scope         string      `json:"scope"`
	Texts         []DraftText `json:"texts"`
	LastSessionID string      `json:"lastSessionId,omitempty"`
}

// Like last_session_selection, New Chat supersedes the previous choice
// even when that conversation belonged to a different Host.
type savedSelection struct {
	Owner     string `json:"owner"`
	SessionID string `json:"sessionId"`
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

// Text eviction must leave the other per-Host data in this encrypted record intact.
type draftArchive struct {
	LastSession  *savedSelection                  `json:"lastSession,omitempty"`
	Texts        []savedDraft                     `json:"texts"`
	Replies      map[string]ReplyIndex            `json:"replyVersions"`
	Seen         map[string]savedSessionSeen      `json:"sessionSeen,omitempty"`
	Workspace    map[string]string                `json:"workspaceSelection,omitempty"`
	Organization map[string]WorkspaceOrganization `json:"workspaceOrganization,omitempty"`
	Folders      map[string][]SessionFolder       `json:"sessionFolders,omitempty"`
	ByCreated    map[string]bool                  `json:"sessionSortCreated,omitempty"`
	Created      map[string]map[string]int64      `json:"sessionCreated,omitempty"`
}

func (d *drafts) read() (draftArchive, error) {
	var record draftArchive
	data, err := d.store.Read()
	if err != nil || data == nil {
		return record, err
	}
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) {
		if json.Unmarshal(data, &record) != nil || record.Replies == nil {
			return draftArchive{}, vault.ErrInvalid
		}
	} else if json.Unmarshal(data, &record.Texts) != nil {
		return draftArchive{}, vault.ErrInvalid
	}
	return record, nil
}

func (d *drafts) write(record draftArchive) error {
	var payload any = record.Texts
	if record.LastSession != nil || len(record.Replies) != 0 || len(record.Seen) != 0 || len(record.Workspace) != 0 || len(record.Organization) != 0 ||
		len(record.Folders) != 0 || len(record.ByCreated) != 0 || len(record.Created) != 0 {
		// Older clients require a replyVersions object in this format.
		if record.Replies == nil {
			record.Replies = make(map[string]ReplyIndex)
		}
		payload = record
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return d.store.Write(data)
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
	record, err := s.drafts.read()
	if err != nil {
		return DraftPage{}, err
	}
	if target != s.draftTarget() {
		return DraftPage{}, errDisconnected
	}
	if last := record.LastSession; last != nil && last.Owner == target.owner {
		page.LastSessionID = last.SessionID
	}
	for _, row := range record.Texts {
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
	record, err := s.drafts.read()
	if err != nil {
		return err
	}
	// Preserve the original client's ordering, including edits of older drafts.
	rows := record.Texts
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
	record.Texts = rows
	return s.drafts.write(record)
}

func (s *Service) SaveLastSession(scope, sessionID string) error {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	target := s.draftTarget()
	if scope == "" || target.key != scope {
		return errDisconnected
	}
	record, err := s.drafts.read()
	if err != nil {
		return err
	}
	if target != s.draftTarget() {
		return errDisconnected
	}
	if sessionID == "" {
		if record.LastSession == nil {
			return nil
		}
		record.LastSession = nil
	} else {
		choice := savedSelection{Owner: target.owner, SessionID: sessionID}
		if record.LastSession != nil && *record.LastSession == choice {
			return nil
		}
		record.LastSession = &choice
	}
	return s.drafts.write(record)
}
