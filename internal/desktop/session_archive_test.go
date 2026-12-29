package desktop

import (
	"context"
	"errors"
	"testing"
)

func TestArchiveSessions(t *testing.T) {
	s, _ := commandHost(t, func(_ context.Context, _ string, _ commandObject) commandObject {
		t.Error("stale or invalid request reached the Host")
		return nil
	})
	connection, _ := s.PromptConnection()
	for _, ids := range [][]string{nil, {"a", "a"}, {" "}, {"a", "\nb"}} {
		if _, err := s.ArchiveSessions(t.Context(), connection, "scope", ids); !errors.Is(err, errArchiveSelection) {
			t.Fatal("invalid selection accepted")
		}
	}
	for _, source := range []string{connection, connection + "-stale"} {
		if _, err := s.ArchiveSessions(t.Context(), source, "stale", []string{"a"}); !errors.Is(err, errDisconnected) {
			t.Fatal("wrong connection or missing mux accepted")
		}
	}
}
