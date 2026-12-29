package mobile

import (
	"encoding/base64"
	"errors"
	"testing"
)

func TestReplayMixedShare(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	const id = "mixed:preview"
	offerReplay(id)
	frames := [][]byte{append([]byte{2, 1}, []byte("说明")...), {2, 0xff, 0xd8, 0xff}, {3, 137, 80, 78, 71, 13, 10, 26, 10}, []byte("note.txt"), []byte("document"), nil}
	closed := 0
	f, err := page.resolve(id, true, func(ticket string, accept bool) ([]byte, error) {
		if ticket != id {
			t.Fatal("wrong ticket")
		}
		if !accept {
			closed++
			return nil, nil
		}
		part := frames[0]
		frames = frames[1:]
		return part, nil
	})
	if err != nil || len(frames) != 5 || f.PhotoCount != 2 || f.DocumentCount != 1 || f.Text != "说明" {
		t.Fatal("unexpected count or eager access", err)
	}
	for _, media := range []string{"image/jpeg", "image/png"} {
		part, err := f.NextAttachment()
		if err != nil || part.MediaType != media || !part.End || closed != 0 {
			t.Fatal("lost image or closed shared ticket too soon", err)
		}
	}
	if f.batch.size != 11 {
		t.Fatal("re-encoded bytes not charged to batch")
	}
	doc, err := f.NextAttachment()
	if err != nil || doc.Name != "note.txt" || doc.Data != base64.StdEncoding.EncodeToString([]byte("document")) || !doc.End || closed != 1 || f.batch.size != 19 {
		t.Fatal("unexpected document or budget", err)
	}
	if _, err = f.NextAttachment(); !errors.Is(err, errReplayStale) || closed != 1 {
		t.Fatal("replayed a consumed batch")
	}
}

func TestReplayMixedBudget(t *testing.T) {
	for _, header := range [][]byte{nil, {1}, {0, 0}, {1, 0}, {5, 5}, {255, 255}, append([]byte{1, 1}, []byte("密码：")...)} {
		f := OpenedFile{batch: &sharedAttachments{id: "mixed:a"}}
		if f.readShare(header) == nil {
			t.Fatal("invalid header accepted")
		}
	}
	for _, header := range [][]byte{{0, 2}, {2, 0}, {1, 8}} {
		f := OpenedFile{batch: &sharedAttachments{id: "mixed:a"}}
		if f.readShare(header) != nil {
			t.Fatal("valid batch rejected")
		}
	}
	frames := [][]byte{{2, 0xff, 0xd8, 0xff}, []byte("x.txt"), []byte("ab")}
	closed := false
	f := OpenedFile{PhotoCount: 1, DocumentCount: 1, batch: &sharedAttachments{size: sharedBatchMax - 4, read: func(_ string, accept bool) ([]byte, error) {
		if !accept {
			closed = true
			return nil, nil
		}
		part := frames[0]
		frames = frames[1:]
		return part, nil
	}}}
	if _, err := f.NextAttachment(); err != nil || closed {
		t.Fatal(err)
	}
	if part, err := f.NextAttachment(); err == nil || err.Error() != "share/too-large" || part != nil || !closed {
		t.Fatal("accepted a file beyond combined limit", err)
	}
}

func TestReplayPageLifetime(t *testing.T) {
	unloads := 0
	page := ReplayPage{OnUnload: func() { unloads++ }}
	defer page.Close()
	page.Pending(nil)
	offerReplay("mixed:pause")
	current, err := page.resolve("mixed:pause", true, func(string, bool) ([]byte, error) { return []byte{1, 1}, nil })
	if err != nil {
		t.Fatal(err)
	}
	withdrawReplay("mixed:pause")
	if current.Current() || unloads != 0 {
		t.Fatal("backgrounding must revoke only the pending offer")
	}
	offerReplay("mixed:resume")
	if page.Pending(nil) != "mixed:resume" {
		t.Fatal("page lost on pause")
	}
	leaveReplayPage()
	leaveReplayPage()
	if unloads != 1 || page.Pending(nil) != "" {
		t.Fatal("page reload must discard drafts exactly once")
	}
	offerReplay("new")
	if page.Pending(nil) != "new" {
		t.Fatal("could not bind the new document")
	}
	withdrawReplay("new")
}

func TestReplayMixedCancelBeforeHeader(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	const id = "mixed:reading"
	offerReplay(id)
	started, finish := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		f, err := page.resolve(id, true, func(_ string, approve bool) ([]byte, error) {
			if !approve {
				return nil, nil
			}
			close(started)
			<-finish
			return []byte{1, 1}, nil
		})
		if f != nil {
			t.Error("cancelled preview escaped")
		}
		result <- err
	}()
	<-started
	page.CancelAttachments(id)
	close(finish)
	if err := <-result; !errors.Is(err, errReplayStale) {
		t.Fatal("accepted late metadata", err)
	}
	offerReplay("mixed:new")
	page.CancelAttachments(id)
	if page.Pending(nil) != "mixed:new" {
		t.Fatal("cancelled replacement")
	}
	withdrawReplay("mixed:new")
}
