package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/Swkings/dsh-Go/internal/live2d"
)

func TestLive2DStorageAndConfirmation(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("AppData", base)
	s := New(func(string, any) {})
	defer s.ServiceShutdown()
	ctx := t.Context()
	empty, err := s.Live2D(ctx, "info", "", "")
	if err != nil || empty["installed"] != false {
		t.Fatal("unexpected companion pack", err)
	}
	a, err := s.TavernCreateCard("海", "test", "Hello")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.TavernCreateCard("星", "test", "Hi")
	if err != nil {
		t.Fatal(err)
	}
	first, companion, err := s.modelPaths(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, _, err := s.modelPaths(b.ID)
	if err != nil || first == second || first == companion {
		t.Fatal("storage scope collision")
	}
	for _, invalid := range []string{"../", "MISSING"} {
		if _, err = s.Live2D(ctx, "info", invalid, ""); err == nil || err.Error() != "live2d/notInstalled" {
			t.Fatal("unknown card accepted")
		}
	}
	if err = os.MkdirAll(filepath.Join(first, "pack"), 0700); err != nil {
		t.Fatal(err)
	}
	info, err := s.Live2D(ctx, "info", a.ID, "")
	if err != nil || info["installed"] != true || info["problem"] == "" {
		t.Fatal("missing damage report", err)
	}
	if _, err := s.Live2D(ctx, "open", a.ID, info["revision"].(string)); err == nil {
		t.Fatal("damaged pack accepted")
	}
	if _, err := s.Live2D(ctx, "remove", a.ID, "other"); err == nil || err.Error() != "live2d/stale" {
		t.Fatal("accepted stale review")
	}
	if _, err := s.Live2D(ctx, "remove", a.ID, info["revision"].(string)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(first, "pack")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("did not remove damaged pack")
	}
	if _, _, err := s.tavern.ExportCard(a.ID, true); err != nil {
		t.Fatal("model removal affected original card", err)
	}
}

func TestLive2DLateCloseAndShutdown(t *testing.T) {
	s := New(func(string, any) {})
	stage, err := live2d.Serve(fstest.MapFS{}, false)
	if err != nil {
		t.Fatal(err)
	}
	s.models.stage = stage
	defer s.ServiceShutdown()
	if _, err := s.Live2D(t.Context(), "close", "", "expired"); err != nil || s.models.stage != stage {
		t.Fatal("late close retired replacement")
	}
	if _, err := s.Live2D(t.Context(), "close", "", stage.Ticket); err != nil || s.models.stage != nil {
		t.Fatal("current stage not retired")
	}
	stage, err = live2d.Serve(fstest.MapFS{}, false)
	if err != nil {
		t.Fatal(err)
	}
	s.models.stage = stage
	s.ServiceShutdown()
	if s.models.stage != nil {
		t.Fatal("stage survived shutdown")
	}
	if _, err := s.Live2D(t.Context(), "open", "", ""); err == nil || err.Error() != "live2d/cancelled" {
		t.Fatal("new stage opened during shutdown")
	}
}

func TestLive2DShelfCompanionOnly(t *testing.T) {
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("AppData", base)
	s := New(func(string, any) {})
	defer s.ServiceShutdown()
	ctx := t.Context()
	card, err := s.TavernCreateCard("Sea", "test", "Hello")
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"add", "activate", "removeShelved"} {
		if _, err := s.Live2D(ctx, action, card.ID, ""); err == nil || err.Error() != "live2d/unavailable" {
			t.Fatal("tavern accepted companion action", action, err)
		}
	}
	info, err := s.Live2D(ctx, "info", card.ID, "")
	if _, ok := info["shelf"]; err != nil || ok {
		t.Fatal("tavern exposed companion roster", err)
	}
	root, _, err := s.modelPaths("")
	if err != nil {
		t.Fatal(err)
	}
	key := "0123456789abcdef0123456789abcdef"
	path := filepath.Join(root, "shelf", key)
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "shelf.json"), []byte(`{"key":"`+key+`","name":"A"}`), 0600); err != nil {
		t.Fatal(err)
	}
	info, err = s.Live2D(ctx, "info", "", "")
	rows, ok := info["shelf"].([]live2d.Character)
	if err != nil || !ok || len(rows) != 1 || rows[0].Name != "A" || info["installed"] != false {
		t.Fatal("removed active pack hid the other character", err)
	}
	if _, err := s.Live2D(ctx, "activate", "", rows[0].Ticket); err == nil || err.Error() != "live2d/noRuntime" {
		t.Fatal("unverified roster entry activated", err)
	}
	if _, err := s.Live2D(ctx, "removeShelved", "", key); err == nil || err.Error() != "live2d/stale" {
		t.Fatal("raw directory key authorized deletion", err)
	}
}
