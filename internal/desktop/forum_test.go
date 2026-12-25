package desktop

import (
	"testing"

	"github.com/Swkings/dsh-Go/internal/forum"
)

func TestForumConfirmationPrecedesAccountAccess(t *testing.T) {
	s := New(nil)
	if _, err := s.ForumPublish(t.Context(), forum.Draft{}, false); err == nil || err.Error() != "forum/confirmation" {
		t.Fatal("missing publication confirmation")
	}
	if _, err := s.ForumAccount(t.Context(), "unknown", 0); err == nil || err.Error() != "forum/invalid" {
		t.Fatal("unknown action should not open the system browser or access credentials")
	}
}
