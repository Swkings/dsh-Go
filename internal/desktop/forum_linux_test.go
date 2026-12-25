//go:build !android

package desktop

import (
	"os"
	"testing"

	"github.com/zalando/go-keyring"
)

// Use a temporary profile and the same isolated Secret Service as the pairing
// tests. This exercises process restart without launching the approval page.
func TestForumPendingLogin(t *testing.T) {
	if os.Getenv("DSH_TEST_ISOLATED_KEYRING") != "1" {
		keyring.MockInit()
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := New(nil)
	if _, err := s.forum.Begin(); err != nil {
		t.Fatal(err)
	}
	reopened := New(nil)
	status, err := reopened.ForumAccount(t.Context(), "status", 0)
	if err != nil || !status.Waiting || status.SignedIn || status.User != nil {
		t.Fatal("pending request lost after restart", err)
	}
	if _, err = reopened.ForumAccount(t.Context(), "cancel", 0); err != nil {
		t.Fatal(err)
	}
	status, err = s.ForumAccount(t.Context(), "status", 0)
	if err != nil || status.Waiting || status.SignedIn {
		t.Fatal("cancellation not persisted", err)
	}
	if err := s.forum.Complete("invalid"); err == nil || err.Error() != "forum/no-pending" {
		t.Fatal("the canceled request was still valid")
	}
}
