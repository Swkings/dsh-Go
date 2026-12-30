//go:build server && ohos

package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/Swkings/dsh-Go/internal/remote/wire/wiretest"
	"github.com/Swkings/dsh-Go/internal/testengine"
)

// Only the account and signaling plane are local fixtures. The client uses
// Wails, the private ArkTS storage channel and the repository's Node tunnel.
func TestArkCloud(t *testing.T) {
	if os.Getenv("DSH_ARK_TEST_MODULE") == "" {
		t.Skip("requires the N-API adapter")
	}
	base, token := testengine.Start(t)
	server := wiretest.Start(t, base, token, true)
	user := server.AddAccount(t)
	in, err := json.Marshal(map[string]string{"cloud": server.URL, "password": user.Password})
	if err != nil {
		t.Fatal(err)
	}
	testAddon(t, string(in))
	if user.ClientPlatform.Load() != "ohos" || user.Discoveries.Load() != 1 || !user.Revoked.Load() {
		t.Fatal("unexpected platform, unconfirmed gateway access or missing revocation")
	}
}

func TestCloudRequiresPrivateStorage(t *testing.T) {
	replies := make(chan []byte, 1)
	b, err := open(func(raw []byte) { replies <- raw }, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close()
	for _, step := range []struct {
		name string
		args []any
		want string
	}{
		{"CloudState", []any{}, "vault/unavailable"},
		{"CloudLogin", []any{"", "", "", ""}, "vault/unavailable"},
		{"CloudState", []any{"another-record"}, "ohos/unsupported"},
		{"ConnectCloud", []any{"host", "", "other"}, "ohos/unsupported"},
		{"CloudClaimPairing", []any{"ticket"}, "ohos/unsupported"},
		{"CloudRemoveHost", []any{"host"}, "ohos/unsupported"},
		{"Compaction", []any{"session", "scope"}, "ohos/unsupported"},
		{"CloudUploadTarget", []any{}, ""},
		{"CloudUpload", []any{"host", "session", "id"}, "WORKSPACE_UPLOAD_UNSUPPORTED"},
		{"CloudUpload", []any{"host", "session", "id", "path"}, "ohos/unsupported"},
	} {
		if !b.send(message(t, b, step.name, step.args...)) {
			t.Fatal("could not enqueue", step.name)
		}
		if got := companionFrame[response](t, replies); got.Error != step.want || got.Result != nil {
			t.Fatal("unexpected document access", step.name, got.Error)
		}
	}
}
