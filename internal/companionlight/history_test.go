package companionlight

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/vault"
	"github.com/zalando/go-keyring"
)

type testArchive struct {
	data                         []byte
	readErr, writeErr, deleteErr error
	beforeRead                   func()
	writes                       int
}

func (s *testArchive) Read() ([]byte, error) {
	if s.beforeRead != nil {
		s.beforeRead()
	}
	return s.data, s.readErr
}
func (s *testArchive) Write(data []byte) error {
	s.writes++
	if s.writeErr != nil {
		return s.writeErr
	}
	s.data = data
	return nil
}
func (s *testArchive) Delete() error {
	if s.deleteErr != nil {
		return s.deleteErr
	}
	s.data = nil
	return nil
}

func loadArchive(t *testing.T, a Archive) *History {
	t.Helper()
	h, err := a.Load()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHistoryTurns(t *testing.T) {
	a := Archive{Store: &testArchive{}}
	h := loadArchive(t, a)
	if h.Mind != DeepSeek() || h.Lines == nil || h.Revision != "" {
		t.Fatal("wrong initial state")
	}
	for i := 0; i < 100; i++ {
		if err := h.Complete(fmt.Sprintf("问%d", i), fmt.Sprintf("答%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	h.Draft = "  没回的话\n"
	if err := a.Save(t.Context(), h); err != nil {
		t.Fatal(err)
	}
	pending := loadArchive(t, a)
	if len(pending.Lines) != 80 || pending.Lines[0] != (Line{"user", "问60"}) || pending.Lines[79] != (Line{"assistant", "答99"}) {
		t.Fatal("lost recent turns")
	}
	if pending.Revision == "" || pending.Revision != h.Revision || pending.Draft != h.Draft {
		t.Fatal("lost offline draft")
	}
	if pending.Complete(pending.Draft, " \n") != ErrInvalid || pending.Draft != h.Draft || len(pending.Lines) != 80 {
		t.Fatal("failed turn changed history")
	}
	if err := pending.Complete(pending.Draft, "在呀"); err != nil || pending.Draft != "" || pending.Lines[78].Text != h.Draft {
		t.Fatal("turn did not consume draft")
	}
	if err := a.Save(t.Context(), pending); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(t.Context(), h); err != ErrChanged {
		t.Fatal("old page replaced a completed reply")
	}
	stale := loadArchive(t, a)
	pending.Lines = nil
	if err := a.Save(t.Context(), pending); err != nil || pending.Lines == nil {
		t.Fatal("clear did not persist an empty list")
	}
	if err := a.Save(t.Context(), stale); err != ErrChanged || len(loadArchive(t, a).Lines) != 0 {
		t.Fatal("stale history resurrected")
	}
	if err := a.Forget(); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(t.Context(), pending); err != ErrChanged || loadArchive(t, a).Revision != "" {
		t.Fatal("late save restored a deleted record")
	}
}

func TestHistoryServiceKey(t *testing.T) {
	a := Archive{Store: &testArchive{}}
	h := loadArchive(t, a)
	secret := rand.Text()
	h.Mind.APIKey = " " + secret + " "
	if a.Save(t.Context(), h) != nil || h.Mind.APIKey != secret {
		t.Fatal("configuration not saved")
	}
	h = loadArchive(t, a)
	next := DeepSeek()
	next.BaseURL += "/v1/messages/"
	next.Model = "another-model"
	if h.Configure(next, false) != nil || h.Mind.APIKey != secret {
		t.Fatal("equivalent endpoint lost key")
	}
	for _, edit := range []func(*Mind){
		func(m *Mind) { m.BaseURL = "https://other.invalid/v1" },
		func(m *Mind) { m.BaseURL += "/other" },
		func(m *Mind) { m.API = OpenAICompletions },
	} {
		modified := h.Mind
		edit(&modified)
		attempt := *h
		attempt.Mind = modified
		if a.Save(t.Context(), &attempt) != ErrInvalid {
			t.Fatal("direct edit carried key to another endpoint")
		}
		for _, incoming := range []string{secret, ""} {
			attempt = *h
			modified.APIKey = incoming
			if attempt.Configure(modified, false) != nil || attempt.Mind.APIKey != "" {
				t.Fatal("reused key across services")
			}
		}
	}
	next.BaseURL = "https://example.invalid/v1"
	next.APIKey = rand.Text()
	if h.Configure(next, false) != nil || a.Save(t.Context(), h) != nil || loadArchive(t, a).Mind.APIKey != next.APIKey {
		t.Fatal("new key not accepted")
	}
	if h.Configure(next, true) != nil || a.Save(t.Context(), h) != nil || loadArchive(t, a).Mind.APIKey != "" {
		t.Fatal("failed to forget key")
	}
}

func TestHistoryVaultPrivacy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("isolated XDG config test")
	}
	keyring.MockInit()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	id := rand.Text()
	a := Archive{Store: vault.Record(id)}
	h := loadArchive(t, a)
	secret, draft := rand.Text(), rand.Text()
	h.Mind.APIKey, h.Draft = secret, draft
	if err := a.Save(t.Context(), h); err != nil {
		t.Fatal(err)
	}
	h = loadArchive(t, a)
	if h.Mind.APIKey != secret || h.Draft != draft {
		t.Fatal("vault round trip failed")
	}
	data, err := os.ReadFile(filepath.Join(dir, "dsh-go", id+".bin"))
	if err != nil || bytes.Contains(data, []byte(secret)) || bytes.Contains(data, []byte(draft)) {
		t.Fatal("missing or exposed ciphertext")
	}
	public, err := json.Marshal(h)
	if err != nil || bytes.Contains(public, []byte(secret)) || !bytes.Contains(public, []byte(draft)) {
		t.Fatal("invalid public state")
	}
	for _, v := range []any{h, h.Mind, historyRecord{History: *h, Key: secret}} {
		log := fmt.Sprintf("%v %+v %#v", v, v, v)
		if strings.Contains(log, secret) || strings.Contains(log, draft) {
			t.Fatal("sensitive log rendering")
		}
	}
	if err := a.Forget(); err != nil || loadArchive(t, a).Mind.APIKey != "" {
		t.Fatal("vault deletion failed")
	}
}

func TestHistoryRefusesCorruptOrFailedStorage(t *testing.T) {
	store := &testArchive{}
	a := Archive{Store: store}
	h := loadArchive(t, a)
	failure := errors.New(rand.Text())
	store.readErr = failure
	if _, err := a.Load(); err != vault.ErrUnavailable {
		t.Fatal("unfiltered vault read failure")
	}
	store.readErr = nil
	store.writeErr = failure
	if err := a.Save(t.Context(), h); err != vault.ErrUnavailable || h.Revision != "" {
		t.Fatal("failed write advanced revision")
	}
	store.deleteErr = failure
	if err := a.Forget(); err != vault.ErrUnavailable {
		t.Fatal("unfiltered vault delete failure")
	}
	store.writeErr = nil
	h.Lines = []Line{{Role: "user", Text: "unfinished"}}
	if err := a.Save(t.Context(), h); err != ErrInvalid || store.data != nil {
		t.Fatal("partial turn persisted")
	}
	store.data = []byte("{")
	if _, err := a.Load(); err != vault.ErrInvalid {
		t.Fatal("accepted corrupted data")
	}
	if err := a.Save(t.Context(), h); err != vault.ErrInvalid || string(store.data) != "{" {
		t.Fatal("overwrote corrupted record")
	}
}

func TestHistoryCancelDuringRevisionRead(t *testing.T) {
	store := &testArchive{}
	archive := Archive{Store: store}
	h := loadArchive(t, archive)
	h.Draft = "保留草稿"
	if err := archive.Save(t.Context(), h); err != nil {
		t.Fatal(err)
	}
	revision := h.Revision
	if err := h.Complete(h.Draft, "已生成"); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reading := make(chan struct{})
	store.writes = 0
	store.beforeRead = func() {
		store.beforeRead = nil
		close(reading)
		<-ctx.Done()
	}
	result := make(chan error, 1)
	go func() { result <- archive.Save(ctx, h) }()
	select {
	case <-reading:
		cancel()
	case err := <-result:
		t.Fatal("did not read current revision", err)
	}
	if err := <-result; err != context.Canceled || store.writes != 0 || h.Revision != revision {
		t.Fatal("cancelled save wrote a reply or advanced the revision", err, store.writes)
	}
	if saved := loadArchive(t, archive); saved.Draft != "保留草稿" || len(saved.Lines) != 0 || saved.Revision != revision {
		t.Fatal("cancelled reply replaced the durable draft")
	}
}
