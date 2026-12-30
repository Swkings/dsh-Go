package gateway

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/vault"
	"github.com/flynn/noise"
)

type settingsStore struct {
	raw           []byte
	blocked, drop bool
}

func (s *settingsStore) Read() ([]byte, error) { return s.raw, nil }
func (s *settingsStore) Write(raw []byte) error {
	if s.blocked {
		return vault.ErrUnavailable
	}
	if !s.drop {
		s.raw = raw
	}
	return nil
}
func (s *settingsStore) Delete() error { s.raw = nil; return nil }

func savedRelay(t *testing.T) (Identity, *settingsStore) {
	t.Helper()
	device, _ := noise.DH25519.GenerateKeypair(rand.Reader)
	peer, _ := noise.DH25519.GenerateKeypair(rand.Reader)
	endpoint, err := relayURL("https://relay.test/base", peer.Public)
	if err != nil {
		t.Fatal(err)
	}
	id := Identity{key: device, peer: peer.Public, relay: endpoint, relayToken: rand.Text()}
	store := new(settingsStore)
	book := computers{DeviceKey: device, Hosts: []computerRecord{{Name: "Test", Device: "Client", Peer: id.peer, Relay: id.relay, RelayToken: id.relayToken}}}
	if err = book.save(store); err != nil {
		t.Fatal(err)
	}
	return id, store
}

func TestComputerSettingsBindTokensToRelay(t *testing.T) {
	for _, tc := range []struct {
		name, raw            string
		clear, replace, keep bool
	}{
		{name: "equivalent", raw: "wss://RELAY.test:443/base/", keep: true},
		{name: "different host", raw: "https://new.test/base"},
		{name: "different path", raw: "https://relay.test/other"},
		{name: "different port", raw: "https://relay.test:8443/base"},
		{name: "switch protocol", raw: "http://relay.test/base"},
		{name: "clear relay"},
		{name: "clear token", raw: "https://relay.test/base", clear: true},
		{name: "rotate", raw: "https://relay.test/base", replace: true},
		{name: "move", raw: "wss://next.test/other", replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, store := savedRelay(t)
			key, old := id.ComputerID(), id.relayToken
			view, err := ReadComputerSettings(store, key)
			if err != nil || !view.HasToken || view.Relay != "https://relay.test/base" || view.Revision != "" {
				t.Fatal("legacy record unreadable")
			}
			wire, _ := json.Marshal(view)
			if bytes.Contains(wire, []byte(old)) || strings.Contains(string(wire), "/v1/dial") {
				t.Fatal("unexpected relay material in editor")
			}
			var token, want string
			if tc.keep {
				want = old
			}
			if tc.replace {
				token = rand.Text()
				want = token
			}
			if err = id.SaveComputerSettings(store, key, view.Revision, " Office ", tc.raw, token, tc.clear); err != nil {
				t.Fatal(err)
			}
			next, err := ReadComputerSettings(store, key)
			if err != nil || next.HasToken != (want != "") || next.Name != "Office" || next.Revision == "" {
				t.Fatal("missing update")
			}
			book, err := load(store)
			if err != nil || len(book.Hosts) != 1 || book.Hosts[0].Device != "Client" || book.Hosts[0].RelayToken != want || id.relayToken != want || id.relay != book.Hosts[0].Relay {
				t.Fatal("wrong endpoint or credentials persisted")
			}
			if err = id.SaveComputerSettings(store, key, view.Revision, "Stale", "", old, false); err == nil || err.Error() != "gateway/settings-changed" {
				t.Fatal("stale edit accepted")
			}
		})
	}
}

func TestComputerSettingsRejectInvalidOrUnconfirmedWrite(t *testing.T) {
	id, store := savedRelay(t)
	old, key := id.relayToken, id.ComputerID()
	for _, raw := range []string{"ws://public.invalid", "https://relay.test?q", "https://relay.test/#", "wss://user@relay.test", "https://relay.test:65536", "https://relay.test:0"} {
		err := id.SaveComputerSettings(store, key, "", "", raw, "", false)
		if err == nil || err.Error() != "gateway/invalid-relay" || id.relayToken != old {
			t.Fatal("invalid address accepted or cached")
		}
	}
	store.blocked = true
	if err := id.SaveComputerSettings(store, key, "", "New", "", "", false); !errors.Is(err, vault.ErrUnavailable) || id.relayToken != old {
		t.Fatal("failed save used new settings")
	}
	store.blocked, store.drop = false, true
	if err := id.SaveComputerSettings(store, key, "", "New", "https://next.test", rand.Text(), false); err == nil || err.Error() != "gateway/settings-unconfirmed" || id.relayToken != "" {
		t.Fatal("unverified write reported as success")
	}
}

func TestComputerSettingsLeaveGuestIdentityAlone(t *testing.T) {
	id, store := savedRelay(t)
	id.key, _ = noise.DH25519.GenerateKeypair(rand.Reader)
	before := id.relayToken
	if err := id.SaveComputerSettings(store, id.ComputerID(), "", "Office", "", "", false); err != nil || before != id.relayToken {
		t.Fatal("guest inherited an edit to saved credentials")
	}
}
