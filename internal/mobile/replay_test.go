package mobile

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

func replayFixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../app/test/replay/fixtures/timeline.json")
	var data struct{ File string }
	if err != nil || json.Unmarshal(raw, &data) != nil || data.File == "" {
		t.Fatal("missing Flutter conversation", err)
	}
	return []byte(data.File)
}

func TestReplayLaunchAndDecision(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	offerReplay("cold")
	wakes := 0
	notify := func() { wakes++ }
	if page.Pending(notify) != "cold" || wakes != 0 {
		t.Fatal("lost early launch")
	}
	native := func(id string, accept bool) ([]byte, error) {
		if id != "cold" || !accept {
			t.Fatal("unexpected native read")
		}
		return replayFixture(t), nil
	}
	for _, id := range []string{"", "wrong"} {
		if _, err := page.resolve(id, true, native); !errors.Is(err, errReplayStale) {
			t.Fatal("invalid offer accepted")
		}
	}
	view, err := page.resolve("cold", true, native)
	if err != nil || view.Profile != nil || view.Replay.Title != "修复登录重复提交" || len(view.Replay.Entries) != 14 {
		t.Fatal("original Dart conversation", err)
	}
	if _, err = page.resolve("cold", true, native); !errors.Is(err, errReplayStale) {
		t.Fatal("duplicate decision")
	}
	offerReplay("warm")
	offerReplay("warm")
	withdrawReplay("cold")
	if page.Pending(notify) != "warm" || wakes != 1 {
		t.Fatal("wrong hot delivery")
	}
	cancelled := false
	view, err = page.resolve("warm", false, func(id string, accept bool) ([]byte, error) {
		cancelled = id == "warm" && !accept
		return replayFixture(t), nil
	})
	if view != nil || err != nil || !cancelled || page.Pending(notify) != "" {
		t.Fatal("cancel failed", err)
	}
}

func TestReplayProfileGrant(t *testing.T) {
	profile, err := os.ReadFile("../desktop/testdata/profile.dshgo")
	if err != nil {
		t.Fatal(err)
	}
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	read := func(id string) *OpenedFile {
		t.Helper()
		offerReplay(id)
		file, err := page.resolve(id, true, func(string, bool) ([]byte, error) { return profile, nil })
		if err != nil || file.Profile == nil || file.Replay != nil || !file.Current() || page.Pending(nil) != "" {
			t.Fatal("profile mistaken for a replay or offered twice", err)
		}
		return file
	}
	first := read("a")
	second := read("b")
	if first.Current() || !second.Current() {
		t.Fatal("review crossed a replacement")
	}
	withdrawReplay("a")
	if !second.Current() {
		t.Fatal("previous revocation discarded another file")
	}
	withdrawReplay("b")
	if second.Current() {
		t.Fatal("withdrawn file remained eligible")
	}
}

func TestReplayRejectedContents(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	for _, tc := range []struct {
		raw  []byte
		want string
	}{
		{[]byte("https://example.invalid/file.dshgo"), "share/invalid"},
		{[]byte("<html></html>"), "share/invalid"},
		{make([]byte, replayFileLimit+1), "share/too-large"},
	} {
		offerReplay("id")
		view, err := page.resolve("id", true, func(string, bool) ([]byte, error) { return tc.raw, nil })
		if view != nil || err == nil || err.Error() != tc.want || page.Pending(nil) != "" {
			t.Fatal("unexpected import", err)
		}
	}
}

func TestReplayReplacementDuringRead(t *testing.T) {
	raw := replayFixture(t)
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	offerReplay("a")
	started, finish := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := page.resolve("a", true, func(string, bool) ([]byte, error) {
			close(started)
			<-finish
			return raw, nil
		})
		done <- err
	}()
	<-started
	if page.Pending(nil) != "" {
		t.Fatal("offered a read in progress")
	}
	if _, err := page.Resolve("a", true); !errors.Is(err, errReplayStale) {
		t.Fatal("concurrent read accepted", err)
	}
	offerReplay("b")
	withdrawReplay("a")
	close(finish)
	if err := <-done; !errors.Is(err, errReplayStale) || page.Pending(nil) != "b" {
		t.Fatal("prior grant crossed documents", err)
	}
	withdrawReplay("b")
	if page.Pending(nil) != "" {
		t.Fatal("revocation ignored")
	}
	offerReplay("c")
	page.Close()
	if _, err := page.Resolve("c", true); !errors.Is(err, errReplayStale) {
		t.Fatal("retired service accepted old grant", err)
	}
}

func TestReplaySharedText(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	done := 0
	wake := func() { done++ }
	page.Pending(wake)
	const ticket = "text:first"
	offerReplay(ticket)
	if page.Pending(wake) != ticket || done != 1 {
		t.Fatal("share did not wake the foreground page")
	}
	payload := bytes.TrimSpace(replayFixture(t))
	file, err := page.resolve(ticket, true, func(string, bool) ([]byte, error) { return payload, nil })
	if err != nil || file.Replay != nil || file.Profile != nil || file.Text != string(payload) || !file.Current() {
		t.Fatal("a text envelope was routed as a file", err)
	}
	if _, err := page.resolve(ticket, true, nil); !errors.Is(err, errReplayStale) {
		t.Fatal("duplicate share")
	}
	offerReplay("document")
	if file.Current() || page.Pending(wake) != "document" {
		t.Fatal("superseded share still current")
	}
	const text = "Title\nhttps://example.invalid/item"
	if _, err := page.resolve("document", true, func(string, bool) ([]byte, error) {
		return []byte(text), nil
	}); err == nil {
		t.Fatal("invalid document treated as chat text")
	}
	offerReplay("text:second")
	file, err = page.resolve("text:second", true, func(string, bool) ([]byte, error) {
		return []byte(text), nil
	})
	if err != nil || file.Text != text || file.Profile != nil || file.Replay != nil {
		t.Fatal("shared text changed", err)
	}
	withdrawReplay("text:second")
	if file.Current() {
		t.Fatal("share survived foreground exit")
	}
}

func TestReplayUnsafeSharedText(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	for _, data := range []string{"", " \r\n", "nul\x00", "\xff", "密码：", "dshgo://pair?"} {
		offerReplay("text:preview")
		if file, err := page.resolve("text:preview", true, func(string, bool) ([]byte, error) {
			return []byte(data), nil
		}); err == nil || file != nil {
			t.Fatal("unsafe share reached the bridge")
		}
	}
}
