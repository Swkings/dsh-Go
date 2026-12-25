package social

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSocialClientRequests(t *testing.T) {
	ctx := t.Context()
	self, card := testCard(t, "小雨")
	other, _ := testCard(t, "大雨")
	base := "/api/fish/v1/" + self.FishID
	frame := []byte{255, 0, 3, 2, 1}
	var signatures sync.Map
	var reads, acks atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request body, query or cookies")
		}
		path := r.URL.Path
		route := r.Method + " " + path
		key, stamp, sig := r.Header.Get("X-Fish-Key"), r.Header.Get("X-Fish-Time"), r.Header.Get("X-Fish-Sig")
		public := route == "POST "+base+"/mail" || r.Method == "GET" && strings.HasSuffix(path, "/card")
		if public {
			if key != "" || stamp != "" || sig != "" {
				t.Error("identified a public call")
			}
		} else {
			hash := sha256.Sum256(body)
			signed := strings.Join([]string{"dsh.fish.req.v1", r.Method, path, stamp, hex.EncodeToString(hash[:])}, "\n")
			if key != self.SigningKey || !ed25519.Verify(decode(key, 32), []byte(signed), decode(sig, 64)) {
				t.Error("signature not bound to request bytes")
			}
			if _, loaded := signatures.LoadOrStore(stamp, true); loaded {
				t.Error("reused request timestamp")
			}
		}
		switch route {
		case "PUT " + base + "/card":
			if string(body) != card.Canonical || r.Header.Get("Content-Type") != "application/json; charset=utf-8" {
				t.Error("not the signed card")
			}
		case "GET " + base + "/card", "GET /api/fish/v1/" + other.FishID + "/card":
			io.WriteString(w, card.Canonical)
			return
		case "POST " + base + "/mail":
			if !bytes.Equal(body, frame) || r.Header.Get("Content-Type") != "application/octet-stream" {
				t.Error("expected raw encrypted frame")
			}
		case "GET " + base + "/mail":
			reads.Add(1)
			io.WriteString(w, `{"frames":[{},{"id":"bad","at":34,"body":"__"},{"id":"missing","body":"_w"},{"id":"later","at":39,"body":"_w"}]}`)
			return
		case "POST " + base + "/mail/ack":
			acks.Add(1)
			if string(body) != `{"ids":["bad","later"]}` {
				t.Error("unexpected mailbox acknowledgement")
			}
		case "DELETE " + base + "/card":
			w.WriteHeader(404)
			return
		default:
			t.Error("unexpected method or path")
		}
		w.WriteHeader(204)
	}))
	defer srv.Close()
	client := NewClient(srv.URL + "/")
	client.now = func() time.Time { return time.UnixMilli(12345678) }
	if err := client.PutCard(ctx, self, card); err != nil {
		t.Fatal(err)
	}
	if err := client.PutCard(ctx, other, card); err != errCard {
		t.Fatal("uploaded a foreign card")
	}
	if got, err := client.GetCard(ctx, self.FishID); err != nil || got == nil || got.Canonical != card.Canonical {
		t.Fatal("hosted card", err)
	}
	if _, err := client.GetCard(ctx, other.FishID); err != errCard {
		t.Fatal("accepted another owner's card")
	}
	if err := client.PostMail(ctx, self.FishID, frame); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			got, err := client.FetchMail(ctx, self)
			if err != nil || len(got) != 3 || got[0].ID != "bad" || got[0].At != 34 || len(got[0].Body) != 0 || len(got[1].Body) != 0 || got[2].ID != "later" || !bytes.Equal(got[2].Body, []byte{255}) {
				t.Error("corrupt frame blocked later mail or lost its acknowledgement ID")
			}
		})
	}
	wg.Wait()
	if reads.Load() != 2 {
		t.Fatal("expected both fetches to complete")
	}
	if client.AckMail(ctx, self, nil) != nil || client.AckMail(ctx, self, []string{"bad", "later"}) != nil || acks.Load() != 1 {
		t.Fatal("acknowledgement")
	}
	if err := client.DeleteCard(ctx, self); err != nil {
		t.Fatal("404 should make deletion idempotent", err)
	}
}

func TestSocialSignatureTime(t *testing.T) {
	now := time.UnixMilli(12345678)
	c := NewClient("")
	c.now = func() time.Time { return now }
	for i, tc := range []struct {
		offset int64
		want   string
	}{{0, "12345678"}, {-1, "12345679"}, {1, "12345680"}, {-300000, "12045678"}} {
		now = now.Add(time.Duration(tc.offset) * time.Millisecond)
		if c.signatureTime() != tc.want {
			t.Fatal("clock correction at index", i)
		}
	}
}

func TestSocialClientFailures(t *testing.T) {
	ctx := t.Context()
	self, _ := testCard(t, "测试")
	for i, tc := range []struct {
		status      int
		body, retry string
		want        error
		pause       bool
	}{
		{429, `{"error":"mailbox_full"}`, "60", errMailboxFull, false},
		{413, `{"error":"mailbox_full"}`, "60", errMailboxFull, false},
		{429, `{"error":"rate_limited"}`, "90000", errLimited, true},
		{429, `{"error":"rate_limited"}`, "-1", errLimited, false},
		{429, `{"error":"rate_limited"}`, "later", errLimited, false},
		{429, "<html>Too many requests</html>", "90", errLimited, false},
		{404, "missing", "", errGone, false},
		{401, `{"error":"untrusted response"}`, "", errOffline, false},
		{307, "", "", errOffline, false},
		{500, "", "", errOffline, false},
	} {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			if r.URL.Path == "/redirect" {
				t.Error("followed a redirect")
				return
			}
			w.Header().Set("Retry-After", tc.retry)
			w.Header().Set("Location", "/redirect")
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		}))
		c := NewClient(srv.URL)
		now := time.Unix(0, 0)
		c.now = func() time.Time { return now }
		_, err := c.FetchMail(ctx, self)
		if err != tc.want || c.MailCoolingDown() {
			t.Error("read failure incorrectly paused mail at index", i)
		}
		if err := c.PostMail(ctx, self.FishID, []byte{1}); err != tc.want || c.MailCoolingDown() != tc.pause || hits.Load() != 2 {
			t.Error("unexpected send error, retry or cooldown at index", i)
		}
		if tc.pause {
			c.rememberRetry("1")
			now = now.Add(time.Hour - time.Second)
			if !c.MailCoolingDown() {
				t.Error("shortened a long pause")
			}
			now = now.Add(time.Second)
			if c.MailCoolingDown() {
				t.Error("cooldown exceeds one hour")
			}
		}
		if tc.status == 404 {
			if got, err := c.GetCard(ctx, self.FishID); err != nil || got != nil {
				t.Error("404 must be absence")
			}
		}
		srv.Close()
	}
}

func TestSocialClientAbortedRequests(t *testing.T) {
	self, _ := testCard(t, "雨")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "500")
		io.WriteString(w, `{"frames":[]}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL)
	if _, err := c.FetchMail(t.Context(), self); err != errOffline {
		t.Fatal("accepted interrupted body")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.DeleteCard(ctx, self); err != errOffline {
		t.Fatal("cancellation did not interrupt the request")
	}
	if err := c.PostMail(t.Context(), self.FishID, make([]byte, MaxMailBytes+1)); err != errSize {
		t.Fatal("sent oversized frame")
	}
	if _, err := c.GetCard(t.Context(), "../other"); err != errCard {
		t.Fatal("accepted malformed recipient path")
	}
}
