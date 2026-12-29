package desktop

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func TestDeleteConnection(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	waiting, resume := make(chan struct{}), make(chan struct{})
	original := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/session/list":
			var request commandObject
			if json.NewDecoder(r.Body).Decode(&request) != nil {
				t.Error("bad request")
				return
			}
			rows := []commandObject{{"sessionId": "x", "running": false, "blank": false}}
			json.NewEncoder(w).Encode(commandObject{"type": "server-response", "rpcId": request["rpcId"], "result": commandObject{"ok": true, "value": commandObject{"items": rows}}})
		case "/dsh-go/v1/sessions/deletion":
			w.Write([]byte(`{"version":1,"supported":true}`))
		case "/dsh-go/v1/sessions/delete":
			close(waiting)
			<-resume
			w.Write([]byte(`{"deleted":true,"sessionId":"x"}`))
		default:
			t.Error("unexpected fallback")
		}
	})
	if allowed, err := s.CanDelete(t.Context(), original); err != nil || !allowed {
		t.Fatal("deletion unavailable")
	}
	if code, err := s.Delete(t.Context(), original, " "); err != nil || code != "inventory-changed" {
		t.Fatal("invalid ID accepted")
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.Delete(t.Context(), original, "x")
		done <- err
	}()
	select {
	case <-waiting:
	case <-done:
		t.Fatal("request ended prematurely")
	}
	promptHost(t, s, func(http.ResponseWriter, *http.Request) { t.Error("old intent reached the new Host") })
	close(resume)
	if !errors.Is(<-done, errDisconnected) {
		t.Fatal("late reply accepted")
	}
	if allowed, err := s.CanDelete(t.Context(), original); !errors.Is(err, errDisconnected) || allowed {
		t.Fatal("stale probe accepted")
	}
	if code, err := s.Delete(t.Context(), original, "x"); !errors.Is(err, errDisconnected) || code != "" {
		t.Fatal("stale intent accepted")
	}
}
