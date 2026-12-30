package gateway

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Swkings/dsh-Go/internal/vault"
	"github.com/flynn/noise"
)

// Computer is the only part of a saved pairing visible to the WebView.
type Computer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func computerID(peer []byte) string {
	if len(peer) == 0 {
		return ""
	}
	return fingerprint(peer)[:16]
}

func fingerprint(peer []byte) string {
	sum := sha256.Sum256(peer)
	return hex.EncodeToString(sum[:])
}

func (id Identity) ComputerID() string { return computerID(id.peer) }

type computerRecord struct {
	Peer              []byte
	Name, Device      string
	Addresses         []string
	Relay, RelayToken string
	Revision          string `json:",omitempty"`
}

type computers struct {
	DeviceKey noise.DHKey
	Hosts     []computerRecord
}

func load(store vault.Store) (computers, error) {
	var book computers
	data, err := store.Read()
	if err != nil || data == nil {
		return book, err
	}
	if json.Unmarshal(data, &book) != nil || len(book.DeviceKey.Private) != 32 || len(book.DeviceKey.Public) != 32 {
		return computers{}, vault.ErrInvalid
	}
	return book, nil
}

func (book computers) save(store vault.Store) error {
	data, err := json.Marshal(book)
	if err != nil {
		return err
	}
	return store.Write(data)
}

func Saved(store vault.Store) ([]Computer, error) {
	book, err := load(store)
	if err != nil {
		return nil, err
	}
	list := make([]Computer, 0, len(book.Hosts))
	for _, host := range book.Hosts {
		list = append(list, Computer{ID: computerID(host.Peer), Name: host.Name})
	}
	return list, nil
}

func (book computers) find(key string) int {
	return slices.IndexFunc(book.Hosts, func(host computerRecord) bool { return computerID(host.Peer) == key })
}

var errMissing = errors.New("gateway/not-paired")

func Forget(store vault.Store, key string) error {
	book, err := load(store)
	if err != nil {
		return err
	}
	index := book.find(key)
	if index < 0 {
		return errMissing
	}
	if len(book.Hosts) == 1 {
		return store.Delete()
	}
	book.Hosts = slices.Delete(book.Hosts, index, index+1)
	return book.save(store)
}

func (id *Identity) Reconnect(ctx context.Context, store vault.Store, key string, find bool) (*Session, error) {
	return id.reconnect(ctx, store, key, find, nil)
}

func (id *Identity) ReconnectSession(ctx context.Context, store vault.Store, previous *Session) (*Session, error) {
	return id.reconnect(ctx, store, previous.ComputerID, false, previous)
}

func (id *Identity) reconnect(ctx context.Context, store vault.Store, key string, find bool, previous *Session) (*Session, error) {
	book, err := load(store)
	if err != nil {
		return nil, err
	}
	i := book.find(key)
	if i < 0 {
		return nil, errMissing
	}
	host := book.Hosts[i]
	// ComputerID is a short index, not proof that both endpoints of a
	// resumed session still match. Check before dialing any saved route.
	if previous != nil && (!bytes.Equal(host.Peer, previous.peer) || !bytes.Equal(book.DeviceKey.Public, previous.device)) {
		return nil, errors.New("gateway/computer-changed")
	}
	next := Identity{key: book.DeviceKey, peer: host.Peer, addresses: host.Addresses, relay: host.Relay}
	if find {
		address, err := findAddress(ctx, key, discovery)
		if err != nil {
			return nil, err
		}
		next.addresses = []string{address}
		next.relay = ""
	}
	session, err := next.Connect(ctx, "", host.Device, host.RelayToken)
	if err != nil {
		return nil, err
	}
	if find {
		next.relay, next.relayToken = host.Relay, host.RelayToken
		book.Hosts[i].Addresses = next.addresses
		if err := book.save(store); err != nil {
			session.Close()
			return nil, err
		}
	}
	*id = next
	return session, nil
}

// Establish storage before consuming the single-use code. Session tokens and
// pairing links never enter the record, including when DSH is offline.
func (id *Identity) Remember(ctx context.Context, store vault.Store, link, name, relayToken string) (*Session, error) {
	if link == "" {
		return nil, errors.New("gateway/invalid-link")
	}
	book, err := load(store)
	if err != nil {
		return nil, err
	}
	if book.DeviceKey.Private == nil {
		book.DeviceKey, err = noise.DH25519.GenerateKeypair(rand.Reader)
		if err != nil {
			return nil, err
		}
		if err := book.save(store); err != nil {
			return nil, err
		}
	}
	next := Identity{key: book.DeviceKey}
	session, err := next.Connect(ctx, link, name, relayToken)
	if err != nil {
		return nil, err
	}
	*id = next
	record := computerRecord{
		Revision: rand.Text(), Peer: next.peer, Name: session.Name, Device: name,
		Addresses: next.addresses, Relay: next.relay, RelayToken: next.relayToken,
	}
	if i := book.find(next.ComputerID()); i >= 0 {
		book.Hosts[i] = record
	} else {
		book.Hosts = append(book.Hosts, record)
	}
	if err := book.save(store); err != nil {
		session.Close()
		return nil, errors.New("gateway/save-failed")
	}
	return session, nil
}
