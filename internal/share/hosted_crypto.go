package share

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
)

const hostedMagic = "DSG1"

var brokenLink = errors.New("hosted/broken")

func hostedBox(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, brokenLink
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, brokenLink
	}
	// The Go AEAD prepends its random 12-byte nonce to the ciphertext and
	// 16-byte tag, exactly the WebCrypto viewer's format after the magic.
	return cipher.NewGCMWithRandomNonce(block)
}

func sealHosted(file []byte) ([]byte, string, error) {
	var compressed bytes.Buffer
	z := gzip.NewWriter(&compressed)
	if _, err := z.Write(file); err != nil || z.Close() != nil {
		return nil, "", invalid
	}
	var key [32]byte
	rand.Read(key[:])
	box, err := hostedBox(key[:])
	if err != nil {
		return nil, "", err
	}
	return box.Seal([]byte(hostedMagic), nil, compressed.Bytes(), nil), base64.RawURLEncoding.EncodeToString(key[:]), nil
}

func openHosted(blob []byte, encoded string) ([]byte, error) {
	key, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || !bytes.HasPrefix(blob, []byte(hostedMagic)) {
		return nil, brokenLink
	}
	box, err := hostedBox(key)
	if err != nil {
		return nil, brokenLink
	}
	packed, err := box.Open(nil, nil, blob[len(hostedMagic):], nil)
	if err != nil {
		return nil, brokenLink
	}
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, brokenLink
	}
	defer z.Close()
	file, err := io.ReadAll(io.LimitReader(z, maxFile+1))
	if len(file) > maxFile {
		return nil, tooLarge
	}
	if err != nil {
		return nil, brokenLink
	}
	return file, nil
}
