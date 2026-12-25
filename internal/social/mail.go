package social

import (
	"encoding/json"
	"strings"

	"github.com/flynn/noise"
	"github.com/rivo/uniseg"
)

const MaxMailBytes = 8192

// Noise IK message one: ephemeral key, sealed static key and payload tag.
const firstMessageOverhead = 32 + 48 + 16

type Mail struct {
	Kind string
	From SignedCard
	At   int64
	Body map[string]any
}

func mailPayload(from SignedCard, kind string, at int64, body map[string]any) map[string]any {
	// Normalize typed slices, maps and integers to the same values as the receiver.
	data, err := json.Marshal(map[string]any{"v": 1, "kind": kind, "from": json.RawMessage(from.Canonical), "at": at, "body": body})
	if err != nil {
		return nil
	}
	return parseObject(data)
}

func MailBytes(from SignedCard, kind string, at int64, body map[string]any) int {
	payload := mailPayload(from, kind, at, body)
	if payload == nil {
		return MaxMailBytes + 1
	}
	return len(canonical(payload)) + firstMessageOverhead
}

func handshake(self *Identity, recipient string, peer []byte) (*noise.HandshakeState, error) {
	return noise.NewHandshakeState(noise.Config{
		CipherSuite: noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256),
		Pattern:     noise.HandshakeIK, Initiator: peer != nil, StaticKeypair: self.exchange,
		PeerStatic: peer, Prologue: []byte("dsh.fish.mail.v1\n" + recipient),
	})
}

func SealMail(self *Identity, from, to SignedCard, kind string, at int64, body map[string]any) ([]byte, error) {
	sender, err := VerifyCard(from.Canonical)
	if err != nil || sender.SigningKey != self.SigningKey || sender.PublicKey != self.PublicKey {
		return nil, errMail
	}
	recipient, err := VerifyCard(to.Canonical)
	if err != nil || recipient.PublicKey != to.PublicKey || recipient.SigningKey != to.SigningKey || recipient.Card.FishID != to.Card.FishID {
		return nil, errMail
	}
	payload := mailPayload(sender, kind, at, body)
	content, _ := payload["body"].(map[string]any)
	if !validStamp(at) || !validBody(kind, content) {
		return nil, errMail
	}
	data := []byte(canonical(payload))
	if len(data)+firstMessageOverhead > MaxMailBytes {
		return nil, errSize
	}
	s, err := handshake(self, recipient.Card.FishID, decode(recipient.PublicKey, 32))
	if err != nil {
		return nil, errMail
	}
	frame, _, _, err := s.WriteMessage(nil, data)
	if err != nil {
		return nil, errMail
	}
	return frame, nil
}

func OpenMail(self *Identity, frame []byte) (Mail, error) {
	if len(frame) > MaxMailBytes {
		return Mail{}, errSize
	}
	if len(frame) < firstMessageOverhead {
		return Mail{}, errMail
	}
	s, err := handshake(self, self.FishID, nil)
	if err != nil {
		return Mail{}, errMail
	}
	plain, _, _, err := s.ReadMessage(nil, frame)
	if err != nil {
		return Mail{}, errMail
	}
	payload := parseObject(plain)
	kind, _ := payload["kind"].(string)
	body, _ := payload["body"].(map[string]any)
	at, ok := payload["at"].(int64)
	if payload["v"] != int64(1) || !ok || !validStamp(at) || !validBody(kind, body) {
		return Mail{}, errMail
	}
	// IK authenticates the sender's X25519 key. The card must independently
	// bind that same key to the sender's signed fish ID.
	from, err := VerifyCard(canonical(payload["from"]))
	if err != nil || from.PublicKey != encode(s.PeerStatic()) {
		return Mail{}, errMail
	}
	return Mail{Kind: kind, From: from, At: at, Body: body}, nil
}

func validStamp(v any) bool {
	ms, ok := v.(int64)
	return ok && ms >= 0 && ms <= 8640000000000000
}

func validBody(kind string, body map[string]any) bool {
	if body == nil {
		return false
	}
	token, _ := body["token"].(string)
	switch kind {
	case "pair", "pair_ok":
		return len(body) == 1 && decode(token, 16) != nil
	case "pair_no":
		reason, _ := body["reason"].(string)
		return len(body) == 2 && decode(token, 16) != nil && (reason == "expired" || reason == "used" || reason == "invalid")
	case "card":
		return len(body) == 0
	case "postcard":
		id, _ := body["id"].(string)
		_, report := body["reportForHostOwner"].(string)
		_, guest := body["guestGift"].(string)
		_, host := body["hostGift"].(string)
		lines, ok := body["transcript"].([]any)
		if len(body) != 6 || id == "" || !validStamp(body["at"]) || !report || !guest || !host || !ok || len(lines) > 8 {
			return false
		}
		for _, line := range lines {
			row, _ := line.(map[string]any)
			_, text := row["text"].(string)
			if len(row) != 2 || !text || row["speaker"] != "guest" && row["speaker"] != "host" {
				return false
			}
		}
		return true
	default:
		return validVisit(kind, body)
	}
}

func visitField(value any, limit int, empty bool) bool {
	text, ok := value.(string)
	return ok && (empty || strings.TrimSpace(text) != "") && (limit == 0 || uniseg.GraphemeClusterCount(text) <= limit) && RequirePublicText(text) == nil
}

func validVisit(kind string, b map[string]any) bool {
	id, _ := b["id"].(string)
	if decode(id, 16) == nil {
		return false
	}
	switch kind {
	case "visit_open":
		gift, _ := b["gift"].(string)
		switch gift {
		case "none":
			if b["guestGift"] != "" {
				return false
			}
		case "tea", "pebble", "bookmark", "shell":
			if !visitField(b["guestGift"], 40, false) {
				return false
			}
		default:
			return false
		}
		note, ok := b["note"]
		return len(b) == 7 && ok && (note == nil || visitField(note, 40, true)) && validStamp(b["startedAt"]) && validStamp(b["hostStamp"]) && visitField(b["text"], 120, false)
	case "visit_decline":
		return len(b) == 2 && b["turn"] == int64(1)
	case "visit_reply":
		turn, _ := b["turn"].(int64)
		gift, ok := b["giftName"]
		if len(b) != 4 || !ok || !visitField(b["text"], 120, false) {
			return false
		}
		if turn == 1 {
			return visitField(gift, 40, false)
		}
		return (turn == 2 || turn == 3) && gift == nil
	case "visit_end":
		count, ok := b["realCount"].(int64)
		report, exists := b["reportForHostOwner"]
		lines, _ := b["transcript"].([]any)
		if len(b) != 7 || !exists || !validStamp(b["at"]) || !ok || count < 0 || count > 4 || len(lines) != 4 ||
			!visitField(b["guestGift"], 40, true) || !visitField(b["hostGift"], 40, false) {
			return false
		}
		for i, line := range lines {
			row, _ := line.(map[string]any)
			if len(row) != 2 || row["speaker"] != [2]string{"guest", "host"}[i%2] || !visitField(row["text"], 120, false) {
				return false
			}
		}
		if count == 4 {
			return report == nil
		}
		return visitField(report, 0, false)
	}
	return false
}
