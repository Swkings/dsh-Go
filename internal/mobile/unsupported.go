//go:build !cgo || (!android && !(ios && mobile_engine))

package mobile

func Available() bool { return false }

func invoke(string) (snapshot, error) {
	return snapshot{}, errUnavailable
}
