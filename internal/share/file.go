package share

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

var (
	readFailed  = errors.New("share/read")
	writeFailed = errors.New("share/write")
)

func Open(path string) (*Replay, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, readFailed
	}
	if info.Size() > maxFile {
		return nil, tooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, readFailed
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, readFailed
	}
	return Decode(b)
}

// Replace a pre-existing selection only once the entire private file is ready.
func Save(path string, d Draft) error {
	b, err := Encode(d)
	if err != nil {
		return err
	}
	return WriteFile(path, b)
}

func WriteFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".dshgo-*")
	if err != nil {
		return writeFailed
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if f.Close() != nil || err != nil || os.Rename(f.Name(), path) != nil {
		return writeFailed
	}
	return nil
}
