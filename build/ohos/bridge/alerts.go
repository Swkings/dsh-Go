//go:build server && ohos

package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

type alertRoute struct {
	Key   string `json:"key"`
	Proof string `json:"proof"`
}

type alertChannel struct {
	document context.Context
	stop     context.CancelFunc
	bridge   *bridge
	taps     chan alertRoute
	mu       sync.Mutex
	secret   []byte
}

func (b *bridge) openAlerts(ctx context.Context) (mobile.AlertCommand, func(func(string))) {
	if b.native == nil {
		return nil, nil
	}
	ctx, stop := context.WithCancel(ctx)
	b.alerts = &alertChannel{document: ctx, stop: stop, bridge: b, taps: make(chan alertRoute, 1)}
	return b.alerts.command, b.alerts.listen
}

var errAlert = errors.New("mobile/chat-alert-failed")

// EntryAbility is exported. Bind its opaque route to this installation before
// handing a tap to the active Host. A cold tap must not create a new key.
func (a *alertChannel) sign(ctx context.Context, key string, create bool) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.secret == nil {
		store := nativeStore{ctx, a.bridge, "alertKey"}
		data, err := store.Read()
		if err != nil {
			return "", errAlert
		}
		if data == nil && create {
			data = []byte(rand.Text())
			if err := store.Write(data); err != nil {
				return "", errAlert
			}
		}
		// rand.Text supplies at least 26 base32 characters.
		if len(data) < 26 {
			return "", errAlert
		}
		a.secret = data
	}
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte(key))
	return hex.EncodeToString(mac.Sum(nil)), nil
}

func (a *alertChannel) command(action, key string, option bool) (string, error) {
	ctx := a.document
	// Delivery may hold the feed lock. Only an explicit permission sheet
	// waits on the user, independently of notification delivery.
	if action != "permission" || !option {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	route := alertRoute{Key: key}
	if key != "" && action != "dismiss" {
		proof, err := a.sign(ctx, key, true)
		if err != nil {
			return "", err
		}
		route.Proof = proof
	}
	data, _ := json.Marshal(struct {
		alertRoute
		Option bool `json:"option"`
	}{route, option})
	payload := string(data)
	raw, err := a.bridge.requestNative(ctx, command{Action: "alert." + action, Value: &payload})
	var state string
	if err != nil || json.Unmarshal([]byte(raw), &state) != nil {
		return "", errAlert
	}
	switch state {
	case "granted", "denied", "disabled", "pending", "unsupported":
		return state, nil
	case "ok":
		if action != "permission" {
			return state, nil
		}
	}
	return "", errAlert
}

// Called only by the private N-API completion callback, under bridge.mu.
// Keep the latest navigation and never block the UI thread on a Go callback.
func (a *alertChannel) enqueue(route alertRoute) bool {
	if a == nil || a.document.Err() != nil || len(route.Key) != 64 || strings.Trim(route.Key, "0123456789abcdef") != "" || len(route.Proof) != 64 {
		return false
	}
	select {
	case <-a.taps:
	default:
	}
	a.taps <- route
	return true
}

func (a *alertChannel) listen(listener func(string)) {
	if listener == nil {
		a.stop()
		return
	}
	go func() {
		for {
			select {
			case <-a.document.Done():
				return
			case tap := <-a.taps:
				ctx, cancel := context.WithTimeout(a.document, 10*time.Second)
				proof, err := a.sign(ctx, tap.Key, false)
				cancel()
				if err == nil && a.document.Err() == nil && hmac.Equal([]byte(tap.Proof), []byte(proof)) {
					listener(tap.Key)
				}
			}
		}
	}()
}
