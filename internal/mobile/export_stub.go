//go:build !cgo || (!android && !ios)

package mobile

func ExportFile(string, func(string) error) (bool, error) {
	return false, errDialog
}

func exportCache() string { return "" }
