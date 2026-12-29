package mobile

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"
)

func TestReplaySharedDocuments(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	const id = "documents:example"
	offerReplay(id)
	raw := append([]byte("\ufeff"), bytes.Repeat([]byte("x"), sharedChunkSize-4)...)
	raw = append(raw, []byte("你\r\n")...)
	frames := [][]byte{
		append([]byte{2}, []byte("Caption")...),
		[]byte("笔记.MD"), raw[:sharedChunkSize], raw[sharedChunkSize:], nil,
		[]byte("two.json"), []byte("{}"), nil,
	}
	releases := 0
	f, err := page.resolve(id, true, func(ticket string, accept bool) ([]byte, error) {
		if ticket != id {
			t.Fatal("foreign ticket")
		}
		if !accept {
			releases++
			return nil, nil
		}
		part := frames[0]
		frames = frames[1:]
		return part, nil
	})
	if err != nil || f.Text != "Caption" || f.DocumentCount != 2 || f.PhotoCount != 0 || len(frames) != 7 {
		t.Fatal("metadata accessed the content or changed attachment type", err)
	}
	first, err := f.NextAttachment()
	if err != nil || first.Name != "笔记.MD" || first.MediaType != "text/markdown" || first.End || len(first.Data) != 512<<10 || len(frames) != 3 {
		t.Fatal("split UTF-8 boundary or early next file read", err)
	}
	last, err := f.NextAttachment()
	if err != nil || !last.End || first.Name != last.Name || releases != 0 || len(frames) != 3 {
		t.Fatal("wrong file boundary", err)
	}
	data, err := base64.StdEncoding.DecodeString(first.Data + last.Data)
	if err != nil || !bytes.Equal(raw, data) {
		t.Fatal("changed file bytes")
	}
	second, err := f.NextAttachment()
	if err != nil || !second.End || second.Name != "two.json" || second.MediaType != "application/json" || releases != 1 || len(frames) != 0 {
		t.Fatal("incomplete batch", err)
	}
	f.CloseAttachments()
	if _, err = f.NextAttachment(); !errors.Is(err, errReplayStale) || releases != 1 {
		t.Fatal("replayed or released twice")
	}
}

func TestReplaySharedDocumentRejectsBeforePreview(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	for _, tc := range []struct {
		name   string
		blocks [][]byte
		code   string
		used   int
	}{
		{"../x.txt", nil, "share/document", 0},
		{".hidden.md", nil, "share/document", 0},
		{"x\u202e.txt", nil, "share/document", 0},
		{"x.png", nil, "share/document", 0},
		{"demo.dshgo", nil, "share/document", 0},
		{"demo.json", [][]byte{[]byte("\ufeff{\"dshgo\":1}"), nil}, "share/document", 0},
		{"bad.json", [][]byte{[]byte("{"), nil}, "share/document", 0},
		{"empty.md", [][]byte{nil}, "share/document", 0},
		{"fake.txt", [][]byte{{'a', 0, 'b'}, nil}, "share/document", 0},
		{"invalid.txt", [][]byte{{0xff}, nil}, "share/document", 0},
		{"limit.csv", [][]byte{[]byte("ab")}, "share/too-large", replayFileLimit - 1},
		{"private.md", [][]byte{append(bytes.Repeat([]byte("x"), sharedChunkSize-3), []byte("密")...), []byte("码："), nil}, "share/private", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := "documents:" + t.Name()
			offerReplay(id)
			parts := append([][]byte{{1}, []byte(tc.name)}, tc.blocks...)
			releases := 0
			f, err := page.resolve(id, true, func(_ string, accept bool) ([]byte, error) {
				if !accept {
					releases++
					return nil, nil
				}
				if len(parts) == 0 {
					t.Fatal("unexpected read")
				}
				part := parts[0]
				parts = parts[1:]
				return part, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			f.batch.size = tc.used
			if part, err := f.NextAttachment(); part != nil || err == nil || err.Error() != tc.code || releases != 1 {
				t.Fatal("unverified file was delivered or left open", err)
			}
		})
	}
}

func TestReplaySharedDocumentCancelBetweenChunks(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	const id = "documents:cancel"
	offerReplay(id)
	parts := [][]byte{{2}, []byte("first.txt"), bytes.Repeat([]byte("x"), sharedChunkSize), {'y'}, nil}
	closed := false
	f, err := page.resolve(id, true, func(_ string, accept bool) ([]byte, error) {
		if !accept {
			closed = true
			return nil, nil
		}
		part := parts[0]
		parts = parts[1:]
		return part, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if part, err := f.NextAttachment(); err != nil || part.End || closed {
		t.Fatal("missing initial chunk", err)
	}
	f.CloseAttachments()
	if part, err := f.NextAttachment(); part != nil || !errors.Is(err, errReplayStale) || !closed {
		t.Fatal("cancelled content reappeared", err)
	}
}
