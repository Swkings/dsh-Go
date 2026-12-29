package desktop

import (
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Configure a local route only in testengine's temporary home. Editing the
// allowlist must never request inference or contact the configured provider.
func TestSubagentModelsEngine(t *testing.T) {
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected model request")
		w.WriteHeader(http.StatusNotFound)
	}))
	defer model.Close()
	base, secret := testengine.Start(t)
	ctx := t.Context()
	service := New(nil)
	defer service.ServiceShutdown()
	connect := func() string {
		t.Helper()
		if _, err := service.Connect(ctx, base+"/?token="+url.QueryEscape(secret)); err != nil {
			t.Fatal("test login failed")
		}
		_, conn, err := service.clientConnection()
		if err != nil {
			t.Fatal(err)
		}
		return conn
	}
	conn := connect()
	state, err := service.ReadSubagentModels(ctx, conn, false)
	if err != nil || !state.Available || !state.Writable || state.Enabled || len(state.AllowedModels) != 0 {
		t.Fatal("invalid initial settings", err)
	}
	providers, err := service.Providers(ctx, conn)
	if err != nil {
		t.Fatal("provider settings unavailable", err)
	}
	created, err := service.CreateProvider(ctx, conn, providers.Revision, dsh.ProviderDraft{
		Name: "Local test", API: "openai-completions", BaseURL: model.URL + "/v1", Models: []dsh.ProviderModel{{ID: "iris"}, {ID: "rose"}},
	})
	if err != nil {
		t.Fatal("failed to register isolated route", err)
	}
	id := created.CreatedID
	if _, err := service.SetProviderKey(ctx, conn, created.Revision, id, rand.Text()); err != nil {
		t.Fatal("isolated catalog preparation failed", err)
	}
	if _, err := service.EditSubagentModels(ctx, conn, state.Revision, "enable", "", ""); err == nil || err.Error() != "settings/rejected" {
		t.Fatal("enabled an empty list", err)
	}
	first, err := service.EditSubagentModels(ctx, conn, state.Revision, "add", id, "iris")
	if err != nil || !first.Enabled || len(first.AllowedModels) != 1 || first.AllowedModels[0].Model != "iris" {
		t.Fatal("first pick not atomic", err)
	}
	if _, err := service.EditSubagentModels(ctx, conn, state.Revision, "add", id, "rose"); err == nil || err.Error() != "settings/conflict" {
		t.Fatal("accepted stale revision", err)
	}
	both, err := service.EditSubagentModels(ctx, conn, first.Revision, "add", id, "rose")
	if err != nil || len(both.AllowedModels) != 2 {
		t.Fatal("missing second route", err)
	}
	one, err := service.EditSubagentModels(ctx, conn, both.Revision, "remove", id, "rose")
	if err != nil || len(one.AllowedModels) != 1 {
		t.Fatal("removed the wrong route", err)
	}
	if _, err := service.EditSubagentModels(ctx, conn, one.Revision, "remove", id, "iris"); err == nil || err.Error() != "settings/rejected" {
		t.Fatal("removed final route", err)
	}
	disabled, err := service.EditSubagentModels(ctx, conn, one.Revision, "disable", "", "")
	if err != nil || disabled.Enabled || len(disabled.AllowedModels) != 1 {
		t.Fatal("lost saved routes on disable", err)
	}
	service.Disconnect()
	current := connect()
	if _, err := service.EditSubagentModels(ctx, conn, disabled.Revision, "enable", "", ""); err != errDisconnected {
		t.Fatal("accepted stale connection", err)
	}
	if _, err := service.ReadSubagentModels(ctx, conn, true); err != errDisconnected {
		t.Fatal("read crossed connection", err)
	}
	read, err := service.ReadSubagentModels(ctx, current, false)
	if err != nil || read.Enabled || len(read.AllowedModels) != 1 || read.AllowedModels[0].Provider != id || read.AllowedModels[0].Model != "iris" {
		t.Fatal("reconnect lost selections", err)
	}
}
