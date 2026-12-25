package wire_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote/wire"
	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
)

type object = map[string]any

func dial(t *testing.T, cfg wire.Config) *wire.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	c, err := wire.Dial(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestHostTunnelStreams(t *testing.T) {
	for _, mode := range []string{"relay", "attach", "rtc", "fallback"} {
		t.Run(mode, func(t *testing.T) {
			s := wiretest.Start(t, "", "", mode == "attach" || mode == "fallback")
			if mode == "fallback" {
				s.DropOffers()
			}
			cfg := s.Config
			if mode == "rtc" || mode == "fallback" {
				cfg.ICE = func(context.Context, string) ([]wire.ICEServer, error) { return nil, nil }
			}
			c := dial(t, cfg)
			if mode == "rtc" && c.Transport() == "relay" {
				t.Fatal("did not establish WebRTC")
			}
			if mode != "rtc" && c.Transport() != "relay" {
				t.Fatal("unexpected direct connection")
			}
			ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
			defer stop()
			d, err := c.Call(ctx, "harness.transport.describe", object{})
			if err != nil || d.(object)["hasDsh"] != false {
				t.Fatal("description failed", err)
			}
			if _, err = c.Call(ctx, "unknown", object{}); err == nil {
				t.Fatal("missing RPC error")
			} else if e, ok := errors.AsType[*wire.Error](err); !ok || !e.Remote || e.Code != "METHOD_NOT_FOUND" || e.Retryable {
				t.Fatal("lost explicit RPC error")
			}
			canceled, cancel := context.WithCancel(ctx)
			cancel()
			if _, err = c.Call(canceled, "unknown", nil); !errors.Is(err, context.Canceled) {
				t.Fatal("cancelled call sent")
			}
			for _, op := range []string{"open", "close"} {
				var wg sync.WaitGroup
				for _, stream := range []string{"first", "second"} {
					wg.Go(func() {
						v, err := c.Call(ctx, "harness.remote.stream."+op, object{"streamId": stream, "endpoint": "$events"})
						if err != nil || v.(object)["streamId"] != stream {
							t.Error("misrouted stream response", err)
						}
					})
				}
				wg.Wait()
				want := "harness.remote.frame"
				if op == "close" {
					want = "harness.remote.stream.closed"
				}
				seen := map[string]bool{}
				for range 2 {
					select {
					case event := <-c.Events():
						id, _ := event.Data["streamId"].(string)
						if event.Name != want || seen[id] || id != "first" && id != "second" {
							t.Fatal("misrouted event")
						}
						seen[id] = true
					case <-ctx.Done():
						t.Fatal("stream timeout")
					}
				}
			}
			if c.Close() != nil || c.Close() != nil {
				t.Fatal("close failed")
			}
			select {
			case <-c.Done():
			default:
				t.Fatal("connection remains open")
			}
			select {
			case _, ok := <-c.Events():
				if ok {
					t.Fatal("undrained event")
				}
			case <-ctx.Done():
				t.Fatal("event channel not closed")
			}
		})
	}
}

func TestHostTunnelSlowConsumer(t *testing.T) {
	s := wiretest.Start(t, "", "", false)
	c := dial(t, s.Config)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// A consumer that is blocked fetching a transfer cannot drain events.
	// Every open and close produces one event on the real Node Host.
	for i := 0; i <= cap(c.Events()); i++ {
		op := "open"
		if i%2 == 1 {
			op = "close"
		}
		_, err := c.Call(ctx, "harness.remote.stream."+op, object{"streamId": "queued", "endpoint": "$events"})
		if err != nil {
			t.Fatal("stream request failed", err)
		}
	}
	_, err := c.Call(ctx, "harness.remote.transfer.read", object{})
	if e, ok := errors.AsType[*wire.Error](err); !ok || e.Remote || !e.Retryable || e.Code != "SLOW_CONSUMER" {
		t.Fatal("full event queue did not terminate the RPC", err)
	}
	select {
	case <-c.Done():
	default:
		t.Fatal("connection remains open after event loss")
	}
}

func TestHostTunnelFragmentation(t *testing.T) {
	token := rand.Text()
	echo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" && r.URL.Query().Get("token") == token {
			http.SetCookie(w, &http.Cookie{Name: "dsh-auth-wire", Value: rand.Text()})
			w.WriteHeader(http.StatusSeeOther)
			return
		}
		if _, err := r.Cookie("dsh-auth-wire"); err != nil || r.URL.Path != "/api/echo" {
			w.WriteHeader(403)
			return
		}
		var m struct{ Payload struct{ Args object } }
		if json.NewDecoder(r.Body).Decode(&m) != nil {
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(object{"result": object{"ok": true, "value": m.Payload.Args["text"]}})
	}))
	defer echo.Close()
	for _, mode := range []string{"attach", "rtc"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
			defer cancel()
			s := wiretest.Start(t, echo.URL, token, true)
			cfg := s.Config
			if mode == "rtc" {
				cfg.ICE = func(context.Context, string) ([]wire.ICEServer, error) { return nil, nil }
			}
			c := dial(t, cfg)
			if mode == "rtc" && c.Transport() == "relay" {
				t.Fatal("WebRTC unavailable")
			}
			text := strings.Repeat("测试", 50000)
			if mode == "attach" {
				text = strings.Repeat("a", 4<<20)
				if _, err := c.Call(ctx, "echo", object{"text": text}); err == nil {
					t.Fatal("size limit bypassed")
				}
				if _, err := c.Call(ctx, "remote.secure.negotiate", object{"maxMessageBytes": 16 << 20}); err != nil {
					t.Fatal(err)
				}
			}
			v, err := c.Call(ctx, "harness.remote.call", object{"endpoint": "echo", "args": object{"text": text}})
			if err != nil || v.(object)["value"] != text {
				t.Fatal("fragmented round trip failed", err)
			}
		})
	}
}
