package desktop

import (
	"net/http"
	"testing"
)

func TestNativePanelsPinnedConnection(t *testing.T) {
	s := New(nil)
	defer s.ServiceShutdown()
	connection := promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dsh-go/v1/contributions" {
			t.Error("unexpected bridge access")
		}
		s.Disconnect()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"v":1,"plugins":[]}`))
	})
	if _, err := s.InvokeNativePanelCopy(t.Context(), "retired", "zh", "revision", "preview"); err != errDisconnected {
		t.Fatal("unscoped action", err)
	}
	if _, err := s.ReadNativePanel(t.Context(), "retired", "zh", "revision"); err != errDisconnected {
		t.Fatal("unscoped panel", err)
	}
	if _, err := s.ReadNativePanels(t.Context(), connection, "zh"); err != errDisconnected {
		t.Fatal("accepted old directory", err)
	}
}
