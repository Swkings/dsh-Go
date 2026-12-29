//go:build !windows

package mobile

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func sharedFileSource(t *testing.T, name string, data []byte) *OpenedFile {
	t.Helper()
	page := new(ReplayPage)
	t.Cleanup(page.Close)
	page.Pending(nil)
	const id = "documents:original"
	offerReplay(id)
	parts := [][]byte{{1}, []byte(name)}
	for len(data) > 0 {
		n := min(len(data), sharedChunkSize)
		parts = append(parts, data[:n])
		data = data[n:]
	}
	parts = append(parts, nil)
	f, err := page.resolve(id, true, func(_ string, accept bool) ([]byte, error) {
		if !accept {
			return nil, nil
		}
		p := parts[0]
		parts = parts[1:]
		return p, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f.batch.cache = t.TempDir()
	return f
}

func TestSharedDocumentAnonymousFile(t *testing.T) {
	data := bytes.Repeat([]byte("a"), sharedChunkSize*12+125)
	copy(data[sharedChunkSize*10-1:], "你")
	copy(data[sharedChunkSize*11-1:], "好")
	cases := []struct {
		name string
		data []byte
	}{
		{"big.md", data},
		{"note.pdf", []byte("%PDF-1.7\nExample\n")},
		{"doc.docx", []byte("PK\x03\x04container")},
		{"slides.pptx", []byte("PK\x03\x04container")},
		{"sheet.xlsx", []byte("PK\x03\x04container")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := sharedFileSource(t, tc.name, tc.data)
			part, err := source.NextAttachment()
			if err != nil || part.Data != "" || part.Size != len(tc.data) || !part.End || part.Name != tc.name {
				t.Fatal("expected metadata only", err)
			}
			if entries, err := os.ReadDir(source.batch.cache); err != nil || len(entries) != 0 {
				t.Fatal("a named cache file remained", err)
			}
			encoded, err := json.Marshal(part)
			if err != nil || len(encoded) > 256 || strings.Contains(string(encoded), source.batch.cache) {
				t.Fatal("leaked cache path or data", err)
			}
			file := part.TakeFile()
			if file == nil || part.TakeFile() != nil {
				t.Fatal("missing or reused descriptor")
			}
			defer file.Close()
			read := make([]byte, len(tc.data))
			if _, err := file.ReadAt(read, 0); err != nil || !bytes.Equal(read, tc.data) {
				t.Fatal("stored data changed", err)
			}
		})
	}
}

func TestSharedDocumentDeclineUnknownOrMismatched(t *testing.T) {
	for _, name := range []string{"archive.zip", "fake.docx", "binary.pdf", "script.js", "photo.png"} {
		t.Run(name, func(t *testing.T) {
			f := sharedFileSource(t, name, []byte("wrong format"))
			if part, err := f.NextAttachment(); part != nil || !errors.Is(err, errDocument) {
				t.Fatal("unverified type accepted", err)
			}
		})
	}
	for _, tc := range []struct {
		name string
		last byte
		code string
	}{
		{"broken.csv", 0xff, "share/document"},
		{"nul.txt", 0, "share/document"},
		{"split.txt", 0xf0, "share/document"},
		{"big.json", '}', "share/json-limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := bytes.Repeat([]byte("x"), replayFileLimit+1)
			data[len(data)-1] = tc.last
			f := sharedFileSource(t, tc.name, data)
			if part, err := f.NextAttachment(); part != nil || err == nil || err.Error() != tc.code {
				t.Fatal("invalid large data delivered", err)
			}
			if files, err := os.ReadDir(f.batch.cache); err != nil || len(files) != 0 {
				t.Fatal("temporary file leaked")
			}
		})
	}
}

func TestSharedDocumentWithdrawDuringCopy(t *testing.T) {
	var page ReplayPage
	defer page.Close()
	page.Pending(nil)
	const id = "documents:copy"
	offerReplay(id)
	opened, cancel := make(chan struct{}), make(chan struct{})
	parts := [][]byte{{1}, []byte("one.pdf"), []byte("%PDF-1.7\n")}
	source, err := page.resolve(id, true, func(_ string, accept bool) ([]byte, error) {
		if !accept {
			close(cancel)
			return nil, nil
		}
		if len(parts) == 0 {
			close(opened)
			<-cancel
			return []byte("late data"), nil
		}
		part := parts[0]
		parts = parts[1:]
		return part, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	source.batch.cache = t.TempDir()
	done := make(chan error, 1)
	go func() {
		part, err := source.NextAttachment()
		if part != nil {
			t.Error("cancelled file delivered")
		}
		done <- err
	}()
	select {
	case <-opened:
	case err := <-done:
		t.Fatal("copy ended before cancellation", err)
	}
	if entries, err := os.ReadDir(source.batch.cache); err != nil || len(entries) != 0 {
		t.Error("live copy was visible on disk")
	}
	withdrawReplay(id)
	source.CloseAttachments()
	if err := <-done; !errors.Is(err, errReplayStale) {
		t.Fatal("accepted a revoked file", err)
	}
}
