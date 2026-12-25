// Package social implements the signed public cards and encrypted peer
// messages exchanged through the DSH companion blind mailbox.
package social

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/flynn/noise"
	"golang.org/x/crypto/curve25519"
)

var (
	errIdentity = errors.New("social/identityInvalid")
	errInvite   = errors.New("social/inviteInvalid")
	errCard     = errors.New("social/cardInvalid")
	errPrivate  = errors.New("social/privateText")
	errMail     = errors.New("social/mailInvalid")
	errSize     = errors.New("social/tooLarge")
)

type Identity struct {
	FishID, PublicKey, SigningKey string
	signing                       ed25519.PrivateKey
	exchange                      noise.DHKey
}

type savedKeys struct {
	Signing  string `json:"ed25519"`
	Exchange string `json:"x25519"`
}

func encode(raw []byte) string { return base64.RawURLEncoding.EncodeToString(raw) }

// Go's decoder accepts CR/LF. Require the same unique unpadded spelling as
// the Worker, including the trailing bits.
func decode(text string, size int) []byte {
	if len(text) != base64.RawURLEncoding.EncodedLen(size) {
		return nil
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(text)
	if err != nil || len(raw) != size {
		return nil
	}
	return raw
}

func RandomID() string {
	var bytes [16]byte
	rand.Read(bytes[:])
	return encode(bytes[:])
}

func fishID(signing []byte) string {
	hash := sha256.Sum256(append([]byte("dsh.fish.id.v1\n"), signing...))
	return hex.EncodeToString(hash[:10])
}

func NewIdentity() (*Identity, error) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, errIdentity
	}
	pair, err := noise.DH25519.GenerateKeypair(rand.Reader)
	if err != nil {
		return nil, errIdentity
	}
	return identity(key, pair), nil
}

func identity(signing ed25519.PrivateKey, exchange noise.DHKey) *Identity {
	pub := signing.Public().(ed25519.PublicKey)
	return &Identity{FishID: fishID(pub), PublicKey: encode(exchange.Public), SigningKey: encode(pub), signing: signing, exchange: exchange}
}

// Secret is the original secure-storage value. It belongs only in the vault.
func (i *Identity) Secret() []byte {
	data, _ := json.Marshal(savedKeys{encode(i.signing.Seed()), encode(i.exchange.Private)})
	return data
}

func ParseIdentity(data []byte) (*Identity, error) {
	var keys savedKeys
	if json.Unmarshal(data, &keys) != nil {
		return nil, errIdentity
	}
	seed, private := decode(keys.Signing, ed25519.SeedSize), decode(keys.Exchange, curve25519.ScalarSize)
	if seed == nil || private == nil {
		return nil, errIdentity
	}
	pub, err := curve25519.X25519(private, curve25519.Basepoint)
	if err != nil {
		return nil, errIdentity
	}
	return identity(ed25519.NewKeyFromSeed(seed), noise.DHKey{Private: private, Public: pub}), nil
}

func (i *Identity) sign(message []byte) string {
	return encode(ed25519.Sign(i.signing, message))
}
