package social

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"reflect"
	"strings"
	"testing"
)

func visitLines() []map[string]string {
	return []map[string]string{
		{"speaker": "guest", "text": "午安！"}, {"speaker": "host", "text": "请进。"},
		{"speaker": "guest", "text": "谢谢！"}, {"speaker": "host", "text": "下次见。"},
	}
}

func TestSocialMail(t *testing.T) {
	a, from := testCard(t, "来访者")
	b, to := testCard(t, "主人")
	id := RandomID()
	for _, tc := range []struct {
		kind string
		body map[string]any
	}{
		{"pair", map[string]any{"token": id}},
		{"pair_ok", map[string]any{"token": id}},
		{"pair_no", map[string]any{"token": id, "reason": "expired"}},
		{"card", map[string]any{}},
		{"postcard", map[string]any{"id": "note", "at": 88, "transcript": visitLines(), "guestGift": "茶", "hostGift": "花", "reportForHostOwner": "记得喝茶。"}},
		{"visit_open", map[string]any{"id": id, "startedAt": 5, "hostStamp": 98, "gift": "tea", "guestGift": "茶", "text": strings.Repeat("e\u0301", 120), "note": nil}},
		{"visit_reply", map[string]any{"id": id, "turn": 1, "giftName": "花", "text": "欢迎！"}},
		{"visit_reply", map[string]any{"id": id, "turn": 2, "giftName": nil, "text": "谢谢！"}},
		{"visit_decline", map[string]any{"id": id, "turn": 1}},
		{"visit_end", map[string]any{"id": id, "at": 99, "realCount": 4, "guestGift": "", "hostGift": "花", "reportForHostOwner": nil, "transcript": visitLines()}},
		{"visit_end", map[string]any{"id": id, "at": 99, "realCount": 2, "guestGift": "茶", "hostGift": "花", "reportForHostOwner": "雨停了。", "transcript": visitLines()}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			frame, err := SealMail(a, from, to, tc.kind, 123, tc.body)
			if err != nil || len(frame) != MailBytes(from, tc.kind, 123, tc.body) {
				t.Fatal("invalid outgoing message size", err)
			}
			got, err := OpenMail(b, frame)
			raw, _ := json.Marshal(tc.body)
			if err != nil || got.Kind != tc.kind || got.At != 123 || got.From.Canonical != from.Canonical || !reflect.DeepEqual(got.Body, parseObject(raw)) {
				t.Fatal("lost mail or signed sender", err)
			}
		})
	}
}

func TestSocialMailLimit(t *testing.T) {
	a, from := testCard(t, "A")
	b, to := testCard(t, "B")
	body := map[string]any{"id": "note", "at": 1, "transcript": visitLines(), "guestGift": "", "hostGift": "茶", "reportForHostOwner": ""}
	body["reportForHostOwner"] = strings.Repeat("a", MaxMailBytes-MailBytes(from, "postcard", 1, body))
	frame, err := SealMail(a, from, to, "postcard", 1, body)
	if err != nil || len(frame) != MaxMailBytes {
		t.Fatal("incorrect exact envelope limit", err)
	}
	if _, err := OpenMail(b, frame); err != nil {
		t.Fatal("boundary rejected", err)
	}
	body["reportForHostOwner"] = body["reportForHostOwner"].(string) + "b"
	if _, err := SealMail(a, from, to, "postcard", 1, body); err != errSize {
		t.Fatal("sent oversized mail")
	}
	if _, err := OpenMail(b, append(frame, 0)); err != errSize {
		t.Fatal("accepted oversized mail")
	}
}

func TestSocialMailRejectsInvalidFrames(t *testing.T) {
	a, from := testCard(t, "A")
	b, to := testCard(t, "B")
	c, other := testCard(t, "C")
	empty := map[string]any{}
	frame, err := SealMail(a, from, to, "card", 1, empty)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenMail(c, frame); err != errMail {
		t.Fatal("incorrect recipient")
	}
	frame[len(frame)-1] ^= 1
	if _, err := OpenMail(b, frame); err != errMail {
		t.Fatal("accepted modified frame")
	}
	if _, err := SealMail(c, from, to, "card", 1, empty); err != errMail {
		t.Fatal("signed for wrong sender")
	}
	id := RandomID()
	badLines := visitLines()
	badLines[2]["speaker"] = "host"
	for i, tc := range []struct {
		from SignedCard
		kind string
		body map[string]any
	}{
		{other, "card", empty},
		{from, "card", map[string]any{"extra": "?"}},
		{from, "pair_ok", map[string]any{"token": "bad"}},
		{from, "pair_no", map[string]any{"token": id, "reason": "?"}},
		{from, "visit_open", map[string]any{"id": id, "startedAt": 1, "hostStamp": 2, "gift": "none", "guestGift": "花", "text": "请进", "note": nil}},
		{from, "visit_reply", map[string]any{"id": id, "turn": 1, "giftName": "花", "text": strings.Repeat("e\u0301", 121)}},
		{from, "visit_reply", map[string]any{"id": id, "turn": 1, "giftName": "花", "text": "test@example.org"}},
		{from, "visit_reply", map[string]any{"id": id, "turn": 3, "giftName": "花", "text": "谢啦"}},
		{from, "visit_end", map[string]any{"id": id, "at": 99, "realCount": 4, "guestGift": "", "hostGift": "花", "reportForHostOwner": nil, "transcript": badLines}},
		{from, "visit_end", map[string]any{"id": id, "at": 99, "realCount": 3, "guestGift": "", "hostGift": "花", "reportForHostOwner": nil, "transcript": visitLines()}},
		{from, "unknown", empty},
	} {
		if _, err := SealMail(a, tc.from, to, tc.kind, 1, tc.body); err != errMail {
			t.Fatal("sent invalid content at", i)
		}
		// A client that bypasses outgoing validation still cannot pass the receiver.
		s, err := handshake(a, b.FishID, b.exchange.Public)
		if err != nil {
			t.Fatal("test handshake")
		}
		raw := canonical(mailPayload(tc.from, tc.kind, 1, tc.body))
		ciphertext, _, _, err := s.WriteMessage(nil, []byte(raw))
		if err != nil {
			t.Fatal("test frame")
		}
		if _, err := OpenMail(b, ciphertext); err != errMail {
			t.Fatal("accepted invalid sender or content at", i)
		}
	}
}

func TestSocialWorkerAndAgentInterop(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil || exec.CommandContext(t.Context(), node, "-e", "process.exit(Number(process.versions.node.split('.')[0]) >= 24 ? 0 : 1)").Run() != nil {
		t.Skip("requires Node 24 for the Worker's TypeScript source")
	}
	a, from := testCard(t, "来访者")
	b, to := testCard(t, "主人")
	frame, err := SealMail(a, from, to, "card", 123, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	input, err := json.Marshal(map[string]any{"key": encode(b.exchange.Private), "receiver": json.RawMessage(to.Canonical), "frame": encode(frame)})
	if err != nil {
		t.Fatal("cannot encode test frame")
	}
	cmd := exec.CommandContext(t.Context(), node, "testdata/interop.mjs")
	cmd.Env = []string{"HOME=" + t.TempDir()}
	cmd.Stdin = bytes.NewReader(input)
	reply, err := cmd.Output()
	if err != nil {
		t.Fatal("Worker or Node Noise session rejected the message")
	}
	got, err := OpenMail(a, reply)
	if err != nil || got.Kind != "card" || got.At != 567 || got.From.Canonical != to.Canonical {
		t.Fatal("cannot open Node reply", err)
	}
}
