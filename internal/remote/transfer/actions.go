package transfer

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type Selection struct {
	WorkspaceID string
	SessionID   string
	Titles      map[string]string
}

func (s *Store) Export(ctx context.Context, l Link, selection Selection, saved func(int)) (bool, error) {
	if err := l.require(CanExport); err != nil {
		return false, err
	}
	scope := object{"kind": "workspace", "workspaceId": selection.WorkspaceID}
	if selection.SessionID != "" {
		scope = object{"kind": "session", "sessionId": selection.SessionID}
	} else if selection.WorkspaceID == "" {
		return false, ErrInvalid
	}
	if err := s.unlock(true); err != nil {
		return false, err
	}
	count := 0
	return l.export(ctx, scope, func(e entry, p payload) error {
		title := selection.Titles[e.session]
		if title == "" {
			title = e.session
		}
		b := Backup{ID: newID(), Source: l.Peer, WorkspaceID: selection.WorkspaceID, SessionID: e.session, Title: title,
			CreatedAt: time.Now().UTC(), Through: e.seq, TotalBytes: int64(len(p.data)), SHA256: p.digest, Format: 1}
		if err := s.add(b, p); err != nil {
			return err
		}
		count++
		saved(count)
		return nil
	})
}

// A pending or partial import blocks another attempt even after changing the
// device identity. A completed import can be copied again only after the UI has
// reviewed its request ID, so a second click cannot replay a confirmation.
func (s *Store) Restore(ctx context.Context, l Link, id, workspace, lastRequest string, committing func()) (Restore, error) {
	if err := l.require(CanImport); err != nil {
		return Restore{}, err
	}
	b, ok := s.find(id)
	if !ok {
		return Restore{}, ErrNotFound
	}
	if workspace == "" {
		return Restore{}, ErrInvalid
	}
	for _, r := range s.Restores {
		if r.BackupID != id || !r.Target.SameHost(l.Peer) {
			continue
		}
		if r.SessionID == "" {
			return r, ErrReview
		}
		if r.WorkspaceID == workspace {
			if r.RequestID != lastRequest {
				return r, ErrReview
			}
			break
		}
	}
	data, err := s.read(b.ID + ".enc")
	if err != nil {
		return Restore{}, err
	}
	pending := Restore{BackupID: id, Target: l.Peer, WorkspaceID: workspace, BatchID: newID(), RequestID: newID()}
	recorded := false
	r, err := l.upload(ctx, b, payload{data, b.SHA256}, pending, func() error {
		if err := s.record(pending); err != nil {
			return err
		}
		recorded = true
		committing()
		return nil
	})
	if !recorded {
		return Restore{}, err
	}
	if errors.Is(err, ErrUnknown) {
		return pending, ErrUnknown
	}
	if err != nil && partialID(err) == "" {
		if e := s.Forget(pending.RequestID); e != nil {
			return pending, e
		}
		return Restore{}, err
	}
	return s.complete(pending, r, err)
}

func partialID(err error) string {
	var remote *wire.Error
	if errors.As(err, &remote) && remote.Remote && remote.Code == "SESSION_TRANSFER_WRITE_FAILED" {
		return strings.TrimSpace(stringField(remote.Details, "sessionId"))
	}
	return ""
}

func (s *Store) complete(p Restore, r result, err error) (Restore, error) {
	if err != nil {
		if id := partialID(err); id != "" {
			p.PartialID = id
		} else {
			return p, err
		}
	} else {
		p.SessionID, p.Attached, p.PartialID = r.session, r.attached, ""
	}
	// Return the session ID for manual checking even if recording it fails.
	if s.record(p) != nil {
		return p, ErrRecord
	}
	return p, nil
}

func (s *Store) Check(ctx context.Context, l Link, requestID string) (Restore, error) {
	for _, p := range s.Restores {
		if p.RequestID != requestID || p.SessionID != "" {
			continue
		}
		if p.Target.ID() != l.Peer.ID() {
			return Restore{}, ErrWrongPeer
		}
		r, err := l.check(ctx, p)
		return s.complete(p, r, err)
	}
	return Restore{}, ErrNotFound
}
