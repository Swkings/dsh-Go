//go:build unix

package mobile

import (
	"errors"
	"io"
	"os"
	"syscall"
)

var errReplayRead = errors.New("share/read")

// Only used inside the native file coordinator's read callback. Check the
// opened descriptor and the actual bytes, even if provider metadata changed.
func readReplayDocument(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errReplayRead
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, errReplayRead
	}
	data, err := io.ReadAll(io.LimitReader(f, replayFileLimit+1))
	if err != nil {
		return nil, errReplayRead
	}
	if len(data) > replayFileLimit {
		return nil, errors.New("share/too-large")
	}
	return data, nil
}
