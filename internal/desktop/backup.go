package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"github.com/Swkings/dsh-Go/internal/remote/transfer"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/vault"
)

// A replacement ArkWeb document has a new service while its predecessor
// may still be finishing a restore. Both use the same on-disk catalog.
var backupMu sync.Mutex

func (s *Service) openBackups() (*transfer.Store, error) {
	var root string
	if s.storagePath != nil {
		root = s.storagePath()
	} else if dir, err := os.UserConfigDir(); err == nil {
		root = filepath.Join(dir, "dsh-go")
	}
	if root == "" || s.backupKey == nil {
		return nil, transfer.ErrStorage
	}
	return transfer.Open(filepath.Join(root, "session-backups"), s.backupKey)
}

// Backup returns metadata only. Raw snapshots, batch IDs and key material stay in Go.
func (s *Service) Backup(ctx context.Context, command map[string]any) (map[string]any, error) {
	if !backupMu.TryLock() {
		return nil, errors.New("backup/busy")
	}
	defer backupMu.Unlock()
	store, err := s.openBackups()
	if err != nil {
		return nil, backupError(err)
	}
	return runBackup(ctx, store, s.cloudLink(), command, func(saved int, committing bool) {
		s.emit("backup:progress", map[string]any{"saved": saved, "committing": committing})
	})
}

func runBackup(ctx context.Context, store *transfer.Store, link transfer.Link, cmd map[string]any, progress func(int, bool)) (map[string]any, error) {
	text := func(key string) string { v, _ := cmd[key].(string); return v }
	action := text("action")
	if action == "restore" || action == "forget" || action == "delete" {
		if confirmed, _ := cmd["confirmed"].(bool); !confirmed {
			return nil, errors.New("backup/confirmation")
		}
	}
	if action == "export" || action == "restore" || action == "check" {
		if !link.Live() {
			return nil, transfer.ErrDisconnected
		}
		if text("target") != link.ID() {
			return nil, transfer.ErrWrongPeer
		}
	}
	id := text("id")
	out := map[string]any{}
	var err error
	var result transfer.Restore
	switch action {
	case "list":
	case "export":
		titles := map[string]string{}
		names, _ := cmd["titles"].(map[string]any)
		for key, v := range names {
			if title, ok := v.(string); ok {
				titles[key] = title
			}
		}
		out["saved"] = 0
		out["closeFailed"], err = store.Export(ctx, link, transfer.Selection{
			WorkspaceID: text("workspaceId"), SessionID: text("sessionId"), Titles: titles,
		}, func(count int) { out["saved"] = count; progress(count, false) })
	case "restore":
		result, err = store.Restore(ctx, link, id, text("workspaceId"), text("previous"), func() { progress(0, true) })
	case "check":
		result, err = store.Check(ctx, link, text("requestId"))
	case "delete":
		err = store.Delete(id)
	case "forget":
		err = store.Forget(text("requestId"))
	default:
		return nil, errors.New("backup/invalid-action")
	}
	if result.RequestID != "" {
		out["result"] = restoreSummary(link, result)
	}
	if err != nil {
		out["error"] = backupError(err).Error()
	}
	out["canExport"] = link.Live() && link.Has(transfer.CanExport)
	out["canImport"] = link.Live() && link.Has(transfer.CanImport)
	if link.Live() {
		out["target"] = link.ID()
		out["host"] = link.HostName
	}
	backups := make([]map[string]any, 0, len(store.Backups))
	for _, b := range store.Backups {
		backups = append(backups, map[string]any{
			"id": b.ID, "title": b.Title, "source": b.Source.HostName, "throughSeq": b.Through,
			"createdAt": b.CreatedAt.UnixMilli(), "size": b.TotalBytes,
		})
	}
	restores := make([]map[string]any, 0, len(store.Restores))
	for _, r := range store.Restores {
		restores = append(restores, restoreSummary(link, r))
	}
	out["backups"], out["restores"] = backups, restores
	return out, nil
}

func restoreSummary(link transfer.Link, r transfer.Restore) map[string]any {
	return map[string]any{
		"backupId": r.BackupID, "host": r.Target.HostName, "workspaceId": r.WorkspaceID, "requestId": r.RequestID,
		"sessionId": r.SessionID, "partialId": r.PartialID, "attached": r.Attached,
		"sameHost": link.Live() && r.Target.SameHost(link.Peer), "sameDevice": link.Live() && r.Target.ID() == link.ID(),
	}
}

var backupCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

func backupError(err error) error {
	var host *wire.Error
	if errors.As(err, &host) && backupCode.MatchString(host.Code) {
		return errors.New(host.Code)
	}
	if errors.Is(err, context.Canceled) {
		return errors.New("backup/cancelled")
	}
	for _, safe := range []error{
		transfer.ErrDisconnected, transfer.ErrUnsupported, transfer.ErrInvalid, transfer.ErrIntegrity, transfer.ErrTooLarge,
		transfer.ErrUnknown, transfer.ErrStorage, transfer.ErrMissingKey, transfer.ErrNotFound, transfer.ErrReview,
		transfer.ErrWrongPeer, transfer.ErrRecord, vault.ErrInvalid, vault.ErrUnavailable,
	} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	return errors.New("backup/failed")
}
