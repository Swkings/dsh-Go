package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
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

func TestNativePanelsSessionLifetime(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s := New(nil)
	defer s.ServiceShutdown()
	entered, stopped := make(chan struct{}), make(chan struct{})
	promptHost(t, s, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/dsh-go/v1/contributions":
			_, _ = w.Write([]byte(`{"v":1,"plugins":[{"pkg":"usage","contributes":{"panels":[{"id":"report"}]}}]}`))
		case "/api/pluginManager/listBundles":
			var rpc struct {
				RPCID string `json:"rpcId"`
			}
			if json.NewDecoder(r.Body).Decode(&rpc) != nil {
				t.Error("bad plugin inventory request")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"type": "server-response", "rpcId": rpc.RPCID, "result": map[string]any{"ok": true, "value": []string{}}})
		case "/dsh-go/v1/views/usage/report":
			if r.URL.Query().Get("sessionId") != "chat" {
				t.Error("wrong panel target")
			}
			close(entered)
			select {
			case <-r.Context().Done():
				close(stopped)
			case <-ctx.Done():
			}
		default:
			t.Error("unexpected plugin operation")
		}
	})
	watch, end := context.WithCancel(ctx)
	defer end()
	st := &stream{ctx: watch, cancel: end}
	s.streams["chat"] = st
	key := s.updateChatScope(st, "chat", "snapshot")
	if _, err := s.ReadSessionPanels(ctx, "other", key, "en"); err != errDisconnected {
		t.Fatal("inactive session was accessible")
	}
	tabs, err := s.ReadSessionPanels(ctx, "chat", key, "en")
	if err != nil || len(tabs.Items) != 1 {
		t.Fatal("missing session panel", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := s.ReadSessionPanel(ctx, "chat", key, "en", tabs.Items[0].Revision)
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("view not requested")
	}
	fresh := s.updateChatScope(st, "chat", "snapshot")
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("old session read still running")
	}
	if err := <-done; err != errDisconnected {
		t.Fatal("old view crossed reconnect", err)
	}
	if _, err := s.ReadSessionPanels(ctx, "chat", key, "en"); err != errDisconnected {
		t.Fatal("old key accepted on reconnect")
	}
	if _, err := s.ReadSessionPanel(ctx, "chat", fresh, "en", tabs.Items[0].Revision); err == nil || err.Error() != "panels/stale" {
		t.Fatal("old panel selected on new scope")
	}
	end()
	if _, err := s.ReadSessionPanels(ctx, "chat", fresh, "en"); err != errDisconnected {
		t.Fatal("stopped watch was accessible")
	}
}
