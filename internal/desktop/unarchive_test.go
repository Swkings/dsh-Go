package desktop

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
)

func TestUnarchiveSession(t *testing.T) {
	type obj = commandObject
	responses := []obj{
		{"ok": true, "value": obj{"archivedSessionIds": []string{"other"}}},
		{"ok": true, "value": obj{"archivedSessionIds": []string{}}},
		{"ok": true, "value": obj{"archivedSessionIds": []string{"other", "target"}}},
		{"ok": true, "value": obj{"archivedSessionIds": []any{nil}}},
		{"ok": true, "value": obj{}},
		{"ok": false, "error": obj{"code": "gateway/forbidden", "message": "private diagnostics"}},
	}
	var calls atomic.Int32
	s, _ := commandHost(t, func(_ context.Context, method string, args obj) obj {
		if method != "workspace/unarchiveSession" || !reflect.DeepEqual(args, obj{"request": obj{"sessionId": "target"}}) {
			t.Error("wrong unarchive request")
		}
		return responses[calls.Add(1)-1]
	})
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.UnarchiveSession(t.Context(), connection+"-old", "target"), errDisconnected) ||
		!errors.Is(s.UnarchiveSession(t.Context(), connection, ""), errUnarchive) || calls.Load() != 0 {
		t.Fatal("invalid or stale restore reached the Host")
	}
	for i := range responses {
		err := s.UnarchiveSession(t.Context(), connection, "target")
		if i < 2 && err != nil || i >= 2 && !errors.Is(err, errUnarchive) {
			t.Fatalf("unexpected restore result %d", i)
		}
	}
}

func TestUnarchiveSessionLateReply(t *testing.T) {
	host := make(chan *Service, 1)
	s, _ := commandHost(t, func(_ context.Context, _ string, _ commandObject) commandObject {
		s := <-host
		s.mu.Lock()
		s.connectionGeneration++
		s.mu.Unlock()
		return commandObject{"ok": true, "value": commandObject{"archivedSessionIds": []string{}}}
	})
	host <- s
	connection, err := s.PromptConnection()
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(s.UnarchiveSession(t.Context(), connection, "target"), errDisconnected) {
		t.Fatal("late restore could open a different Host's session")
	}
}
