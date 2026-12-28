package tavern

import (
	"errors"
	"os"
	"testing"
)

func TestDirectorProtectedAncestor(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, `{"user_name":"Alice"}
{"mes":"old","extra":{"dshgo":{"tavernState":{"dshgoSecretRuntime":{},"variables":{"fact":"private"}}}}}`)
	if _, err := l.SendOnly(card, id, "new"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.SetDirector(card, id, true, 1); !errors.Is(err, errDirectorProtected) {
		t.Fatal("descendant treated as unprotected", err)
	}
	if _, err := l.RunDirector(t.Context(), card, id, Channel{}); !errors.Is(err, errDirectorProtected) {
		t.Fatal("manual bypassed ancestor", err)
	}
}

func TestDirectorStorageFailureAndRecovery(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path+".director", 0700); err != nil {
		t.Fatal(err)
	}
	if err := l.publishDirector(path, 0, nil, errShelfBusy); !errors.Is(err, errShelfStorage) {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".director"); err != nil {
		t.Fatal(err)
	}
	if state, err := l.Director(card, id); err != nil || state.Failure != errShelfStorage.Error() {
		t.Fatal("missing storage error", err)
	}
	if err := l.publishDirector(path, 0, nil, errShelfBusy); err != nil {
		t.Fatal(err)
	}
	if state, err := l.Director(card, id); err != nil || state.Failure != errShelfBusy.Error() {
		t.Fatal("obsolete storage error", err)
	}
	if err := l.DeleteChat(card, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".director"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("director record survived deletion")
	}
}
