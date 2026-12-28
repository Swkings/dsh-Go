package share

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestHostedWebCryptoVectors(t *testing.T) {
	data, err := os.ReadFile("../../app/test/share_hosted/fixtures/webcrypto_vectors.json")
	var fixture struct {
		Vectors []struct{ Name, Key, IV, Gzip, Blob, Text string }
	}
	if err != nil || json.Unmarshal(data, &fixture) != nil || len(fixture.Vectors) == 0 {
		t.Fatal("missing WebCrypto fixture")
	}
	for _, v := range fixture.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			blob, _ := base64.StdEncoding.DecodeString(v.Blob)
			file, err := openHosted(blob, v.Key)
			if err != nil || string(file) != v.Text {
				t.Fatal("failed to open WebCrypto blob")
			}
			key, _ := base64.RawURLEncoding.DecodeString(v.Key)
			iv, _ := base64.StdEncoding.DecodeString(v.IV)
			packed, _ := base64.StdEncoding.DecodeString(v.Gzip)
			block, err := aes.NewCipher(key)
			if err != nil {
				t.Fatal("bad key in fixture")
			}
			gcm, err := cipher.NewGCM(block)
			if err != nil || !bytes.Equal(gcm.Seal(append([]byte(hostedMagic), iv...), iv, packed, nil), blob) {
				t.Fatal("WebCrypto framing mismatch")
			}
			blob[len(blob)-1] ^= 1
			if _, err := openHosted(blob, v.Key); err != brokenLink {
				t.Fatal("accepted changed ciphertext")
			}
		})
	}
}

type hostedMemory struct {
	data    []byte
	blocked bool
}

func (s *hostedMemory) Read() ([]byte, error) { return s.data, nil }
func (s *hostedMemory) Write(data []byte) error {
	if s.blocked {
		return vault.ErrUnavailable
	}
	s.data = data
	return nil
}
func (s *hostedMemory) Delete() error { s.data = nil; return nil }

// No sockets: exercise the actual client through an isolated httptest handler.
type hostedHandler http.HandlerFunc

func (handler hostedHandler) RoundTrip(req *http.Request) (*http.Response, error) {
	res := httptest.NewRecorder()
	handler(res, req)
	return res.Result(), nil
}
func hostedDraft() Draft {
	return Draft{Title: "Reviewed title", Start: "2026-01-23T04:05:06Z", Entries: []Entry{{Type: "user", Text: "Reviewed content"}}}
}
func receipt(w http.ResponseWriter) {
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{"id": "K123456789", "expiresAt": time.Now().UTC().Add(30 * 24 * time.Hour), "deleteToken": strings.Repeat("a", 43)})
}

func TestHostedRoundTrip(t *testing.T) {
	ctx := t.Context()
	var blob []byte
	posts, gets, deletes := 0, 0, 0
	store := &hostedMemory{}
	host := hostedHandler(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Scheme != "https" || r.URL.Host != "go.chimneys.ai" || r.URL.Fragment != "" || r.Header.Get("Cookie") != "" ||
			r.Method != http.MethodDelete && r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected destination or credentials")
		}
		if r.Method != "POST" && r.URL.RequestURI() != "/api/v1/c/K123456789" {
			t.Fatal("only the ID may enter the read or delete path")
		}
		switch r.Method {
		case "POST":
			posts++
			blob, _ = io.ReadAll(r.Body)
			if r.URL.RequestURI() != "/api/v1/c?ttl=30d" || r.Header.Get("Content-Type") != "application/octet-stream" || !bytes.HasPrefix(blob, []byte("DSG1")) || bytes.Contains(blob, []byte("Reviewed")) {
				t.Fatal("bad upload format")
			}
			receipt(w)
		case "GET":
			gets++
			_, _ = w.Write(blob)
		case "DELETE":
			deletes++
			if r.Header.Get("Authorization") != "Bearer "+strings.Repeat("a", 43) {
				t.Fatal("missing delete credential")
			}
			if deletes == 1 {
				w.WriteHeader(403)
			} else {
				w.WriteHeader(404)
			}
		}
	})
	h := &Hosted{store: store, transport: host}
	item, err := h.Publish(ctx, hostedDraft(), "30d", true)
	if err != nil || !item.Saved || item.ID != "K123456789" || item.ExpiresAt <= item.CreatedAt || posts != 1 {
		t.Fatal("upload failed")
	}
	h = &Hosted{store: store, transport: host}
	history, err := h.Links()
	if err != nil || len(history) != 1 || history[0] != item {
		t.Fatal("saved history not restored")
	}
	link, err := h.URL(item.ID)
	if err != nil || !strings.HasPrefix(link, hostedOrigin+"/c/"+item.ID+"#k=") {
		t.Fatal("bad share URL")
	}
	public, _ := json.Marshal(history)
	if bytes.Contains(public, []byte("#k=")) || bytes.Contains(public, []byte(h.records[0].Key)) || bytes.Contains(public, []byte(h.records[0].DeleteToken)) {
		t.Fatal("history leaked a secret")
	}
	other := &Hosted{transport: host}
	for _, url := range []string{link, strings.Replace(link, hostedOrigin, "dshgo://go.dshtui.com", 1)} {
		replay, err := other.OpenClipboard(ctx, url)
		if err != nil || replay.Title != item.Title || replay.Entries[0].Text != "Reviewed content" {
			t.Fatal("failed to decode a link from clipboard")
		}
	}
	if _, err := h.Open(ctx, item.ID); err != nil || gets != 3 {
		t.Fatal("could not read from history")
	}
	synctest.Test(t, func(t *testing.T) {
		if _, err := h.Delete(item.ID, true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if len(h.records) != 1 || h.records[0].DeleteError != "hosted/forbidden" || h.records[0].DeleteAt != 0 {
			t.Fatal("lost link on failed delete")
		}
		h.Close()
		h = &Hosted{store: store, transport: host}
		if rows, err := h.Links(); err != nil || len(rows) != 1 || rows[0].DeleteError != "hosted/forbidden" {
			t.Fatal("failed delete not restored")
		}
		if retry, err := h.Delete(item.ID, true); err != nil || retry.DeleteError != "" {
			t.Fatal("could not retry failed delete")
		}
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if len(h.records) != 0 || deletes != 2 {
			t.Fatal("already deleted link not cleared")
		}
	})
	h = &Hosted{store: store, transport: host}
	if items, err := h.Links(); err != nil || len(items) != 0 {
		t.Fatal("delete was not persisted")
	}
}

func TestHostedGuards(t *testing.T) {
	never := hostedHandler(func(http.ResponseWriter, *http.Request) { t.Fatal("network access before validation") })
	store := &hostedMemory{blocked: true}
	h := &Hosted{store: store, transport: never}
	ctx := t.Context()
	link := hostedOrigin + "/c/K123456789#k=" + strings.Repeat("a", 42) + "A"
	for _, s := range []string{"", link + "a", strings.Replace(link, "https:", "http:", 1), strings.Replace(link, hostedOrigin, "https://go.chimneys.ai@invalid.test", 1), strings.Replace(link, hostedOrigin, hostedOrigin+":443", 1)} {
		if _, err := h.OpenClipboard(ctx, s); err != brokenLink {
			t.Fatal("accepted malformed link")
		}
	}
	d := hostedDraft()
	if _, err := h.Publish(ctx, d, "30d", false); err != review {
		t.Fatal("missing confirmation")
	}
	if _, err := h.Publish(ctx, d, "7d&unsafe", true); err != review {
		t.Fatal("invalid TTL")
	}
	if _, err := h.Publish(ctx, d, "forever", true); err != vault.ErrUnavailable {
		t.Fatal("expected vault error")
	}
	d.Entries[0].Text = link
	if _, err := h.Publish(ctx, d, "30d", true); err != review {
		t.Fatal("nested share key not rejected")
	}
	store.data = []byte("[] invalid")
	h = &Hosted{store: store, transport: never}
	if _, err := h.Publish(ctx, hostedDraft(), "30d", true); err != vault.ErrInvalid {
		t.Fatal("corrupt history silently replaced")
	}
}

func TestHostedLostReceiptAndRedirect(t *testing.T) {
	for code, want := range map[int]error{201: hostedUnknown, 503: hostedUnknown, 307: errors.New("hosted/rejected"), 413: tooLarge, 429: errors.New("hosted/rate-limited")} {
		calls := 0
		h := Hosted{store: &hostedMemory{}, transport: hostedHandler(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Location", "https://invalid.test/leak")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, "invalid receipt")
		})}
		_, err := h.Publish(t.Context(), hostedDraft(), "30d", true)
		if err == nil || err.Error() != want.Error() || calls != 1 || len(h.records) != 0 {
			t.Fatalf("unexpected behavior for %d", code)
		}
	}
}

func TestHostedSaveFailureAndDuplicate(t *testing.T) {
	start := make(chan struct{})
	finish := make(chan struct{})
	store := &hostedMemory{}
	calls := 0
	h := Hosted{store: store, transport: hostedHandler(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method == http.MethodPost {
			close(start)
			<-finish
			store.blocked = true
			receipt(w)
		} else {
			store.blocked = true
			w.WriteHeader(204)
		}
	})}
	done := make(chan bool)
	ctx := context.Background()
	go func() {
		item, err := h.Publish(ctx, hostedDraft(), "30d", true)
		done <- err == nil && !item.Saved
	}()
	<-start
	if _, err := h.Publish(ctx, hostedDraft(), "30d", true); err != hostedBusy {
		t.Fatal("duplicate POST allowed")
	}
	close(finish)
	if !<-done {
		t.Fatal("upload was already live despite vault failure")
	}
	items, err := h.Links()
	if err != nil || len(items) != 1 || items[0].Saved {
		t.Fatal("lost in-memory link")
	}
	store.blocked = false
	items, err = h.Links()
	if err != nil || len(items) != 1 || !items[0].Saved || calls != 1 {
		t.Fatal("local retry failed or contacted host")
	}
	store.blocked = true
	if _, err := h.Delete(items[0].ID, true); err != vault.ErrUnavailable || h.records[0].DeleteAt != 0 {
		t.Fatal("accepted an unpersisted confirmation for a saved link")
	}
	synctest.Test(t, func(t *testing.T) {
		store.blocked = false
		if _, err := h.Delete(items[0].ID, true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if len(h.records) != 1 || h.records[0].DeleteError != "hosted/deleted-local" || calls != 2 {
			t.Fatal("local cleanup failure not reported")
		}
		if _, err := h.URL(items[0].ID); err != hostedGone {
			t.Fatal("remotely deleted link can still be copied")
		}
	})
}
