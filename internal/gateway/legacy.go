package gateway

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
)

// A Flutter computer entry is a public identity hint, never a credential.
type ComputerHint struct {
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
}

func ComputerFingerprint(key string) string {
	peer, err := base64.RawURLEncoding.Strict().DecodeString(key)
	if err != nil || len(peer) != 32 {
		return ""
	}
	return fingerprint(peer)
}

// Compare the whole public key fingerprint before opening storage, contacting
// a relay or consuming a new one-time code.
func CheckPairLink(link, expected string) error {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || u.Scheme != "dshgo" || u.Host != "pair" || expected == "" {
		return errors.New("gateway/invalid-link")
	}
	if ComputerFingerprint(u.Query().Get("k")) != expected {
		return errors.New("gateway/computer-changed")
	}
	return nil
}
