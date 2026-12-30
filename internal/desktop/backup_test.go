package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/remote/transfer"
	"github.com/Swkings/dsh-Go/internal/remote/wire"
)

type backupRPC struct{}

func (backupRPC) Has(capability string) bool                                { return capability == transfer.CanImport }
func (backupRPC) Done() <-chan struct{}                                     { return nil }
func (backupRPC) Call(context.Context, string, map[string]any) (any, error) { panic("unexpected RPC") }

func TestBackupRequiresConfirmationAndTargetBinding(t *testing.T) {
	store, err := transfer.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	link := transfer.Link{RPC: backupRPC{}, Peer: transfer.Peer{HostName: "Host", Server: "private", DeviceID: "private", HostID: "private", Fingerprint: "private"}}
	for _, op := range []string{"delete", "restore", "forget"} {
		_, err = runBackup(t.Context(), store, link, map[string]any{"action": op}, nil)
		if err == nil || err.Error() != "backup/confirmation" {
			t.Fatal("unconfirmed operation")
		}
	}
	_, err = runBackup(t.Context(), store, link, map[string]any{"action": "restore", "target": "another", "confirmed": true}, nil)
	if !errors.Is(err, transfer.ErrWrongPeer) {
		t.Fatal("confirmation reused against another host")
	}
	out, err := runBackup(t.Context(), store, link, map[string]any{"action": "list"}, nil)
	if err != nil || out["canImport"] != true || out["canExport"] != false || out["target"] != link.ID() {
		t.Fatalf("capability negotiation %v", err)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "private") {
		t.Fatal("exposed host identity")
	}
	offline, err := runBackup(t.Context(), store, transfer.Link{}, map[string]any{"action": "list"}, nil)
	if err != nil || offline["canImport"] != false || offline["canExport"] != false {
		t.Fatal("offline browsing failed")
	}
}

func TestBackupNeverExposesTransportDetails(t *testing.T) {
	if backupError(errors.New("private address")).Error() != "backup/failed" {
		t.Fatal("raw failure escaped")
	}
	err := &wire.Error{Code: "PERMISSION_DENIED", Remote: true, Details: map[string]any{"text": "private"}}
	if backupError(err).Error() != err.Code {
		t.Fatal("lost host code")
	}
}

func TestBackupDocumentReplacement(t *testing.T) {
	dir := t.TempDir()
	key := new(memoryStore)
	list := map[string]any{"action": "list"}
	next := NewWithPlatform(nil, nil, Platform{BackupKey: key, StoragePath: func() string { return dir }})
	first := NewWithPlatform(nil, nil, Platform{BackupKey: key, StoragePath: func() string {
		if _, err := next.Backup(t.Context(), list); err == nil || err.Error() != "backup/busy" {
			t.Fatal("replacement opened a catalog still in use", err)
		}
		return dir
	}})
	for _, view := range []*Service{first, next} {
		if _, err := view.Backup(t.Context(), list); err != nil || key.data != nil {
			t.Fatal("empty catalog should not generate a key", err)
		}
	}
	next.storagePath = func() string { return "" }
	if _, err := next.Backup(t.Context(), list); !errors.Is(err, transfer.ErrStorage) {
		t.Fatal("missing native directory fell back to desktop storage", err)
	}
}
