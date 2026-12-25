package wire

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/flynn/noise"
)

var codec = base64.RawURLEncoding.Strict()

func bytesOf(v any) ([]byte, error) {
	s := str(v)
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return nil, invalid()
	}
	b, err := codec.DecodeString(s)
	if err != nil {
		return nil, invalid()
	}
	return b, nil
}

func (l *link) handshake(ctx context.Context, cfg Config) error {
	prologue := "DSH-REMOTE\x00v=1\x00connection=" + l.id + "\x00host=" + l.host + "\x00client=" + l.device
	state, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:     noise.HandshakeIK, Initiator: true, Prologue: []byte(prologue),
		StaticKeypair: cfg.DeviceKey, PeerStatic: cfg.HostKey,
	})
	if err != nil {
		return invalid()
	}
	first, _, _, err := state.WriteMessage(nil, nil)
	if err != nil {
		return &Error{Code: "SECURE_CHANNEL_FAILED"}
	}
	if err = l.signal(ctx, "secure.handshake", object{"step": 1, "data": codec.EncodeToString(first)}); err != nil {
		return err
	}
	p, err := l.wait(ctx, l.control, "secure.handshake")
	if err != nil {
		return err
	}
	data, err := bytesOf(p["data"])
	if err != nil || p["step"] != float64(2) {
		return invalid()
	}
	body, tx, rx, err := state.ReadMessage(nil, data)
	if err != nil || len(body) != 0 {
		return &Error{Code: "SECURE_CHANNEL_FAILED"}
	}
	out := splitter{format: dshf}
	l.client.send = func(ctx context.Context, b []byte) error {
		return out.each(b, func(part []byte) error {
			counter := tx.Nonce()
			ciphertext, err := tx.Encrypt(nil, nil, part)
			if err != nil {
				return &Error{Code: "SECURE_CHANNEL_FAILED"}
			}
			if l.direct != nil {
				return l.direct.send(ctx, ciphertext)
			}
			return l.send(ctx, l.relay, "relay", object{
				"connectionId": l.id, "targetDeviceId": l.host, "counter": counter, "ciphertext": codec.EncodeToString(ciphertext),
			})
		})
	}
	go l.receive(rx)
	return nil
}

func (l *link) receive(rx *noise.CipherState) {
	c := l.client
	defer close(c.events)
	c.shutdown(l.readMessages(rx))
}

func (l *link) readMessages(rx *noise.CipherState) error {
	c := l.client
	parts, rtc := joiner{format: dshf}, joiner{format: rtch}
	for {
		var m packet
		select {
		case m = <-l.in:
		case <-c.Done():
			return context.Cause(c.ctx)
		}
		ok, err := l.check(c.ctx, m)
		if err != nil {
			return err
		}
		if !ok || m.Type == "signal.ice" || m.Type == "signal.answer" {
			continue
		}
		var data []byte
		if m.source == nil && l.direct != nil {
			data, err = rtc.add(m.data, 4<<20)
			if err != nil {
				return err
			}
			if data == nil {
				continue
			}
		} else {
			if m.Type != "relay" || m.source != l.relay || m.Payload["counter"] != float64(rx.Nonce()) {
				return invalid()
			}
			data, err = bytesOf(m.Payload["ciphertext"])
			if err != nil {
				return err
			}
		}
		part, err := rx.Decrypt(nil, nil, data)
		if err != nil {
			return &Error{Code: "SECURE_CHANNEL_FAILED"}
		}
		buf, err := parts.add(part, c.limit())
		if err != nil {
			return err
		}
		if buf == nil {
			continue
		}
		f, err := decodeMessage(buf)
		if err != nil {
			return err
		}
		if err = c.deliver(f); err != nil {
			return err
		}
	}
}
