package mobile

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
)

func TestReplayPhotoStream(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	const id = "photos:review"
	offerReplay(id)
	raw := make([]byte, 3<<17)
	copy(raw, []byte{137, 80, 78, 71, 13, 10, 26, 10})
	frames := [][]byte{
		append([]byte{2}, []byte("caption")...),
		append([]byte{1}, raw...),
		{3, 1, 2},
		{2, 0xff, 0xd8, 0xff},
	}
	closed := 0
	pull := func(ticket string, accept bool) ([]byte, error) {
		if ticket != id {
			t.Fatal("wrong native source")
		}
		if !accept {
			closed++
			return nil, nil
		}
		frame := frames[0]
		frames = frames[1:]
		return frame, nil
	}
	f, err := page.resolve(id, true, pull)
	if err != nil || !f.OwnsAttachments(id) || f.OwnsAttachments("photos:another") || f.PhotoCount != 2 || f.Text != "caption" || len(frames) != 3 || closed != 0 {
		t.Fatal("invalid metadata or eager read", err)
	}
	first, err := f.NextAttachment()
	if err != nil || first.End || first.MediaType != "image/png" || len(first.Data) != 512<<10 {
		t.Fatal("chunk size or type", err)
	}
	last, err := f.NextAttachment()
	if err != nil || !last.End || last.MediaType != "image/png" || closed != 0 {
		t.Fatal("first photo incomplete", err)
	}
	data, err := base64.StdEncoding.DecodeString(first.Data + last.Data)
	if err != nil || !bytes.Equal(data, append(raw, 1, 2)) {
		t.Fatal("changed bytes")
	}
	second, err := f.NextAttachment()
	if err != nil || second.MediaType != "image/jpeg" || !second.End || closed != 1 {
		t.Fatal("incomplete batch", err)
	}
	f.CloseAttachments()
	if _, err = f.NextAttachment(); !errors.Is(err, errReplayStale) || closed != 1 {
		t.Fatal("accepted twice or double release", err)
	}
}

func TestReplayPhotoCancelDuringRead(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	offerReplay("photos:one")
	first := true
	entered, cancel := make(chan struct{}), make(chan struct{})
	f, err := page.resolve("photos:one", true, func(_ string, accept bool) ([]byte, error) {
		if !accept {
			close(cancel)
			return nil, nil
		}
		if first {
			first = false
			return []byte{1}, nil
		}
		close(entered)
		<-cancel
		return []byte{2, 0xff, 0xd8, 0xff}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := f.NextAttachment(); done <- err }()
	<-entered
	if _, err = f.NextAttachment(); !errors.Is(err, errReplayStale) {
		t.Fatal("concurrent stream accepted", err)
	}
	offerReplay("new-file")
	f.CloseAttachments()
	if err = <-done; !errors.Is(err, errReplayStale) || page.Pending(nil) != "new-file" {
		t.Fatal("cancelled read delivered", err)
	}
}

func TestReplayInvalidPhoto(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	for _, header := range [][]byte{nil, {0}, {10}, append([]byte{1}, []byte("密码：")...)} {
		offerReplay("photos:bad")
		releases := 0
		file, err := page.resolve("photos:bad", true, func(_ string, accept bool) ([]byte, error) {
			if !accept {
				releases++
			}
			return header, nil
		})
		if err == nil || file != nil || releases != 1 {
			t.Fatal("accepted invalid caption/count or leaked source")
		}
	}
	for _, frame := range [][]byte{nil, {3}, {2, 0x89, 0x50}, {3, 0xff, 0xd8, 0xff}, {0, 0xff, 0xd8, 0xff}, {4, 0}} {
		var photos sharedAttachments
		if c, err := photos.chunk(frame); err == nil || c != nil {
			t.Fatal("unverified frame accepted")
		}
	}
	photos := sharedAttachments{photoSize: 20 << 20, media: "image/jpeg"}
	if c, err := photos.chunk([]byte{2, 0}); c != nil || err == nil || err.Error() != "share/too-large" {
		t.Fatal("image budget ignored")
	}
}
