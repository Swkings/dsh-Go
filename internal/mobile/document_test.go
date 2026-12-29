package mobile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDocumentViewerStaging(t *testing.T) {
	cache := t.TempDir()
	file := filepath.Join(cache, exportDirectory, "Monthly report.pdf")
	write := func(path string) error {
		if path != file {
			t.Fatal("unexpected staging location")
		}
		return os.WriteFile(path, []byte("%PDF-1.7"), 0600)
	}
	for _, chooser := range []bool{false, true} {
		view := documentOpener(func() string { return cache }, func(r *documentRequest, path string, share bool) func() {
			data, err := os.ReadFile(path)
			if path != file || share != chooser || err != nil || string(data) != "%PDF-1.7" {
				t.Fatal("incorrect presentation", err)
			}
			if _, err := StageExport(cache, "busy", nil, nil); !errors.Is(err, errDialog) {
				t.Fatal("viewer did not lock staging")
			}
			r.done <- chooser // Quick Look unavailable or system sheet dismissed normally.
			return nil
		})
		err := view(t.Context(), filepath.Base(file), chooser, write)
		if chooser && err != nil || !chooser && !errors.Is(err, errDialog) {
			t.Fatal("native result changed", err)
		}
		if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("staged document left behind")
		}
	}
	view := documentOpener(func() string { return cache }, nil)
	if err := view(t.Context(), "../external.pdf", false, nil); !errors.Is(err, errDialog) {
		t.Fatal("caller chose a path", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	err := view(ctx, filepath.Base(file), false, func(path string) error { cancel(); return write(path) })
	if !errors.Is(err, context.Canceled) {
		t.Fatal("presented stale document", err)
	}
}

func TestDocumentViewerDismissal(t *testing.T) {
	cache := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dismiss := make(chan *documentRequest, 1)
	view := documentOpener(func() string { return cache }, func(r *documentRequest, path string, chooser bool) func() {
		cancel()
		return func() { dismiss <- r }
	})
	finished := make(chan error, 1)
	go func() {
		finished <- view(ctx, "book.xlsx", false, func(path string) error { return os.WriteFile(path, []byte("sheet"), 0600) })
	}()
	var r *documentRequest
	select {
	case r = <-dismiss:
	case err := <-finished:
		t.Fatal("returned before dismissal", err)
	case <-t.Context().Done():
		t.Fatal("stale document still presented")
	}
	file := filepath.Join(cache, exportDirectory, "book.xlsx")
	if _, err := os.Stat(file); err != nil {
		t.Fatal("file removed while still displayed")
	}
	r.done <- false
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatal("missed cancellation", err)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("document still staged after dismissal")
	}
}
