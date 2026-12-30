package gateway

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net/url"
	"strings"

	"github.com/Swkings/dsh-Go/internal/vault"
)

// The dial endpoint includes the peer's routing ID. Only expose the editable
// base URL and whether authentication is configured.
type ComputerSettings struct {
	Name     string `json:"name"`
	Relay    string `json:"relay"`
	HasToken bool   `json:"hasToken"`
	Revision string `json:"revision"`
}

func relayBase(endpoint string) (string, error) {
	if endpoint == "" {
		return "", nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Fragment != "" || !strings.HasSuffix(u.EscapedPath(), "/v1/dial") {
		return "", vault.ErrInvalid
	}
	u.RawQuery = ""
	u.Host = strings.ToLower(u.Host)
	switch u.Scheme {
	case "wss":
		u.Scheme = "https"
		u.Host = strings.TrimSuffix(u.Host, ":443")
	case "ws":
		u.Scheme = "http"
		u.Host = strings.TrimSuffix(u.Host, ":80")
	default:
		return "", vault.ErrInvalid
	}
	return strings.TrimSuffix(u.String(), "/v1/dial"), nil
}

func ReadComputerSettings(store vault.Store, key string) (ComputerSettings, error) {
	book, err := load(store)
	if err != nil {
		return ComputerSettings{}, err
	}
	i := book.find(key)
	if i < 0 {
		return ComputerSettings{}, errMissing
	}
	host := book.Hosts[i]
	relay, err := relayBase(host.Relay)
	if err != nil {
		return ComputerSettings{}, err
	}
	return ComputerSettings{host.Name, relay, host.RelayToken != "", host.Revision}, nil
}

func (id *Identity) SaveComputerSettings(store vault.Store, key, revision, name, relay, token string, clearToken bool) error {
	book, err := load(store)
	if err != nil {
		return err
	}
	i := book.find(key)
	if i < 0 {
		return errMissing
	}
	host := &book.Hosts[i]
	if host.Revision != revision {
		return errors.New("gateway/settings-changed")
	}
	old, err := relayBase(host.Relay)
	if err != nil {
		return err
	}
	relay, token = strings.TrimSpace(relay), strings.TrimSpace(token)
	if relay == "" {
		host.Relay, host.RelayToken = "", ""
	} else {
		endpoint, err := relayURL(relay, host.Peer)
		if err != nil {
			return err
		}
		base, err := relayBase(endpoint)
		if err != nil {
			return err
		}
		host.Relay = endpoint
		// An old token may never follow an edit to a different relay or path.
		if token != "" || clearToken || base != old {
			host.RelayToken = token
		}
	}
	if name = strings.TrimSpace(name); name != "" {
		host.Name = name
	}
	host.Revision = rand.Text()
	if err := book.save(store); err != nil {
		return err
	}
	// The generic Reconnect command also has a cached identity. Keep guests
	// and other peers independent of the saved device's relay settings.
	cached := bytes.Equal(id.peer, host.Peer) && bytes.Equal(id.key.Public, book.DeviceKey.Public)
	if cached {
		id.relay, id.relayToken = "", ""
	}
	saved, err := load(store)
	if err != nil {
		return err
	}
	j := saved.find(key)
	if j < 0 || saved.Hosts[j].Revision != host.Revision || saved.Hosts[j].Name != host.Name ||
		saved.Hosts[j].Relay != host.Relay || saved.Hosts[j].RelayToken != host.RelayToken {
		return errors.New("gateway/settings-unconfirmed")
	}
	if cached {
		id.relay, id.relayToken = host.Relay, host.RelayToken
	}
	return nil
}
