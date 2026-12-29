//go:build !cgo || (!android && !ios)

package mobile

func resolveReplay(string, bool) ([]byte, error) {
	return nil, errReplayStale
}
