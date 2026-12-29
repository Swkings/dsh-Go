//go:build ios || (linux && !android)

package mobile

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testShareID = "6F34B662-29B6-4DA1-91C2-4790EC65923C"

func putShare(t *testing.T, folder, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, name), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestIOSShareQueue(t *testing.T) {
	dir := t.TempDir()
	mixed := filepath.Join(dir, "mixed-"+testShareID)
	second := filepath.Join(dir, "text-"+testShareID)
	manifest := []byte(`{"text":"说明","files":[{"name":"note.txt","mime":"text/plain"},{"name":"image-2.jpg","mime":"image/jpeg"}],"skipped":[]}`)
	// The host packaging test feeds the manifest encoded by the original Swift target.
	if path := os.Getenv("DSH_IOS_TEST_MANIFEST"); path != "" {
		var err error
		manifest, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	putShare(t, mixed, "manifest.json", manifest)
	image := append([]byte{0xff, 0xd8, 0xff}, bytes.Repeat([]byte{8}, sharedChunkSize)...)
	putShare(t, mixed, "part-1", image)
	putShare(t, mixed, "part-0", []byte("document\r\n"))
	putShare(t, second, "manifest.json", []byte(`{"text":"Next"}`))
	earlier := time.Now().Add(-time.Hour)
	if err := os.Chtimes(mixed, earlier, earlier); err != nil {
		t.Fatal(err)
	}
	var q shareInbox
	var page ReplayPage
	defer page.Close()
	defer q.activate("")
	q.activate(dir)
	id := page.Pending(nil)
	if !strings.HasPrefix(id, "mixed:ios-") || strings.Contains(id, testShareID) || q.transfer.root != nil {
		t.Fatal("premature read or wrong offer")
	}
	f, err := page.resolve(id, true, q.read)
	if err != nil || f.PhotoCount != 1 || f.DocumentCount != 1 || f.Text != "说明" {
		t.Fatal("wrong header", err)
	}
	var got []byte
	for i := 0; i < 2; i++ {
		chunk, err := f.NextAttachment()
		if err != nil || chunk.MediaType != "image/jpeg" || chunk.End != (i == 1) {
			t.Fatal("wrong image chunk", err)
		}
		part, _ := base64.StdEncoding.DecodeString(chunk.Data)
		got = append(got, part...)
	}
	if !bytes.Equal(got, image) {
		t.Fatal("lost image bytes")
	}
	chunk, err := f.NextAttachment()
	if err != nil || !chunk.End || chunk.Name != "note.txt" || chunk.Data != base64.StdEncoding.EncodeToString([]byte("document\r\n")) {
		t.Fatal("wrong document bytes", err)
	}
	if _, err := os.Stat(mixed); !os.IsNotExist(err) {
		t.Fatal("read did not release the original folder")
	}
	q.activate(dir)
	if !f.Current() || page.Pending(nil) != "" {
		t.Fatal("superseded an open review")
	}
	q.finish(id)
	next := page.Pending(nil)
	if f.Current() || !strings.HasPrefix(next, "text:ios-") {
		t.Fatal("next item not offered")
	}
	q.finish(id)
	note, err := page.resolve(next, true, q.read)
	if err != nil || note.Text != "Next" {
		t.Fatal("late close lost the new share", err)
	}
	q.activate("")
	if note.Current() {
		t.Fatal("background did not revoke the text preview")
	}
}

func TestIOSShareBackgroundBeforeReview(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "text-"+testShareID)
	putShare(t, folder, "manifest.json", []byte(`{"text":"https://example.invalid/page","subject":"页面标题"}`))
	var page ReplayPage
	var q shareInbox
	defer page.Close()
	defer q.activate("")
	q.activate(dir)
	previous := page.Pending(nil)
	q.activate("")
	if previous == "" || page.Pending(nil) != "" {
		t.Fatal("background did not withdraw offer")
	}
	q.activate(dir)
	id := page.Pending(nil)
	if id == "" || previous == id {
		t.Fatal("unopened share was lost or reused an old ticket")
	}
	q.finish(previous)
	f, err := page.resolve(id, true, q.read)
	if err != nil || f.Text != "页面标题\nhttps://example.invalid/page" {
		t.Fatal("could not review titled link", err)
	}
	q.finish(id)
	q.activate(dir)
	if f.Current() || page.Pending(nil) != "" {
		t.Fatal("dismissed share was retained")
	}
}

func TestIOSShareTitle(t *testing.T) {
	for _, body := range []string{"hello", "https://example.invalid/News", "https://example.invalid/ more", "file:///example.txt", "https:///path"} {
		if ComposeSharedText(" "+body+" ", "News") != body {
			t.Fatal("added a title to a non-link or duplicated a title")
		}
	}
}

func TestIOSShareInvalid(t *testing.T) {
	for name, body := range map[string]string{
		"no-content": `{}`, "partial": `{"skipped":[{"reason":"unreadable"}]}`,
		"wrong-kind": `{"files":[{"name":"a.txt"}]}`, "limit": `{"text":"` + strings.Repeat("🌊", 100001) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			folder := filepath.Join(dir, "text-"+testShareID)
			putShare(t, folder, "manifest.json", []byte(body))
			var page ReplayPage
			var q shareInbox
			defer page.Close()
			defer q.activate("")
			q.activate(dir)
			id := page.Pending(nil)
			if _, err := page.resolve(id, true, q.read); err == nil {
				t.Fatal("invalid share accepted")
			}
			q.finish(id)
			if _, err := os.Stat(folder); !os.IsNotExist(err) {
				t.Fatal("left a rejected share")
			}
		})
	}
}

func TestIOSShareSources(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "documents-"+testShareID)
	temp := filepath.Join(dir, "."+testShareID)
	putShare(t, temp, "manifest.json", []byte("incomplete"))
	putShare(t, folder, "manifest.json", []byte(`{"files":[{"name":"draft.txt"}]}`))
	putShare(t, folder, "other", []byte("unexpected"))
	if err := os.Symlink("other", filepath.Join(folder, "part-0")); err != nil {
		t.Fatal(err)
	}
	var page ReplayPage
	var q shareInbox
	defer page.Close()
	defer q.activate("")
	q.activate(dir)
	id := page.Pending(nil)
	f, err := page.resolve(id, true, q.read)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.NextAttachment(); !errors.Is(err, errReplayRead) {
		t.Fatal("read through a symbolic link", err)
	}
	q.finish(id)
	if page.Pending(nil) != "" {
		t.Fatal("offered incomplete transfer")
	}
	if _, err := os.Stat(temp); err != nil {
		t.Fatal("removed a current writer's folder")
	}
	putShare(t, folder, "manifest.json", []byte("pending"))
	q.activate(dir)
	pending := page.Pending(nil)
	q.finish(pending)
	if _, err := q.read(pending, true); !errors.Is(err, errReplayStale) {
		t.Fatal("cancelled share remained available")
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatal("did not clear pending attachment")
	}
}
