package tavern

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"testing"
)

func TestDirectorRestoredProtectedDescendant(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, `{"user_name":"Alice"}
{"name":"Guide","mes":"source"}
{"name":"Guide","mes":"restored","extra":{"dshgo":{"tavernState":{"dshgoSecretRuntime":{}}}}}`)
	deleted, err := l.DeleteFrom(card, id, 2)
	if err != nil {
		t.Fatal(err)
	}
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, _ directorInput) {
		directorSuccess(w, "retired-beat")
	})
	if s, err := l.RunDirector(t.Context(), card, id, helper); err != nil || s.Output == nil || s.Stale {
		t.Fatal("source plan unavailable", err)
	}
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	record, err := readDirector(path)
	if err != nil || record.Latest == nil || record.Latest.Source != 1 {
		t.Fatal("wrong plan source", err)
	}
	queued := &directorJob{ctx: t.Context(), cardID: card, source: record.Latest.Source, hash: record.Latest.Hash}
	if _, err := l.UndoDeleteFrom(card, id, deleted.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := l.RunDirector(t.Context(), card, id, helper); !errors.Is(err, errDirectorProtected) {
		t.Fatal("restored branch must reject planning", err)
	}
	if s, err := l.Director(card, id); err != nil || s.Output == nil || !s.Stale {
		t.Error("restored branch still accepts the earlier plan", err)
	}
	if err := l.prepareDirector(path, queued); !errors.Is(err, context.Canceled) {
		t.Error("queued helper admitted a protected branch", err)
	}
	main, requests := promptModel(t)
	if _, err := l.Generate(t.Context(), card, id, "next", main, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded(<-requests), []byte("retired-beat")) {
		t.Error("protected branch received the previous beat")
	}
}

func TestDirectorProtectedDescendantGroup(t *testing.T) {
	g := newDirectorGroupRound(t, 1, false, 0)
	path, err := g.lib.path(g.host, g.id)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	// A promoted node can carry protection without a secret ledger. A
	// subsequent ordinary message must not reactivate the speaker proposal.
	protected := doc.append(doc.leaf(), messageRow("User", "restored", true))
	doc[protected].ProtectedState = true
	doc.append(protected, messageRow("User", "next", true))
	if err := save(path+".tree", encoded(doc)); err != nil {
		t.Fatal(err)
	}
	g.send(t, "")
}
