package mobile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var errDialog = errors.New("share/dialog")

const exportDirectory = "dsh-document-export"

// One picker owns its result until the user cancels or the provider finishes
// writing. A second WebView call must not replace the reviewed bytes.
var exportMu sync.Mutex

type documentPicker struct {
	done chan int
}

func (p *documentPicker) save(cache, name string, write func(string) error, start func(string) bool) (bool, error) {
	return StageExport(cache, name, write, func(path string) (bool, error) {
		if !start(path) {
			return false, errDialog
		}
		switch <-p.done {
		case -2:
			return false, errDialog
		case 0:
			return false, nil
		case 1:
			return true, nil
		default:
			return false, errors.New("share/write")
		}
	})
}

// StageExport holds the private source until the native picker finishes.
func StageExport(cache, name string, write func(string) error, present func(string) (bool, error)) (bool, error) {
	if !filepath.IsAbs(cache) || !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." || strings.ContainsAny(name, "\\\x00") {
		return false, errDialog
	}
	if !exportMu.TryLock() {
		return false, errDialog
	}
	defer exportMu.Unlock()

	// The OS can kill the process while a picker is open. Reclaim only our
	// dedicated staging directory, never other files under the app cache.
	dir := filepath.Join(cache, exportDirectory)
	if os.RemoveAll(dir) != nil || os.Mkdir(dir, 0700) != nil {
		return false, errors.New("share/write")
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, name)
	if err := write(path); err != nil {
		return false, err
	}
	return present(path)
}

type Exporter func(name string, write func(string) error) (bool, error)

func (export Exporter) SaveDocument(name string, data []byte) (bool, error) {
	return export(name, func(path string) error {
		if err := os.WriteFile(path, data, 0600); err != nil {
			return errors.New("share/write")
		}
		return nil
	})
}

func SaveDocument(name string, data []byte) (bool, error) {
	return Exporter(ExportFile).SaveDocument(name, data)
}
