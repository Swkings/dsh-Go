package gateway

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"
)

func TestRelayDestination(t *testing.T) {
	for _, raw := range []string{
		"http://public.example", "wss://user@relay.example", "https://relay.example/?query",
		"ws://192.168.2.1:80/#extra", "file:///tmp/relay",
	} {
		if _, err := relayURL(raw, make([]byte, 32)); err == nil {
			t.Fatal("unexpected relay destination")
		}
	}
	for _, raw := range []string{"ws://127.0.0.1:8080/home/", "https://relay.example/home", "http://[::1]/home/"} {
		address, err := relayURL(raw, make([]byte, 32))
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(address)
		if err != nil || u.Path != "/home/v1/dial" || len(u.Query().Get("id")) != 43 || len(u.Query()) != 1 {
			t.Fatal("malformed relay route")
		}
	}
}

func TestStreamBlockedWriteAndDeadline(t *testing.T) {
	session := &Session{streams: map[uint32]*stream{}}
	st := &stream{session: session, cond: sync.NewCond(new(sync.Mutex))}
	if err := st.SetDeadline(time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("read deadline ignored")
	}
	if _, err := st.Write([]byte{1}); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal("write deadline ignored")
	}
	st.SetDeadline(time.Time{})
	done := make(chan error, 2)
	go func() { _, err := st.Read(make([]byte, 1)); done <- err }()
	go func() { _, err := st.Write([]byte{1}); done <- err }()
	st.shutdown(net.ErrClosed)
	for range 2 {
		select {
		case err := <-done:
			if !errors.Is(err, net.ErrClosed) {
				t.Fatal("wrong closure result")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("blocked after closing")
		}
	}
}

func TestPairRequiresIdentityOrLink(t *testing.T) {
	var id Identity
	for _, link := range []string{"", "dshgo://pair?v=1", "https://example.com/"} {
		if _, err := id.Connect(context.Background(), link, "test", ""); err == nil {
			t.Fatal("invalid pairing accepted")
		}
	}
}
