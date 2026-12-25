package wire

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"time"
	"unicode/utf8"
)

type frame struct {
	V         int    `json:"v"`
	ID        string `json:"id"`
	Type      string `json:"type"`
	Timestamp int64  `json:"timestamp"`
	Payload   object `json:"payload"`
}

func newFrame(kind string, p object) frame {
	return frame{1, rand.Text(), kind, time.Now().UnixMilli(), p}
}
func (f frame) encode() ([]byte, error) {
	b, err := json.Marshal(f)
	if err != nil {
		return nil, invalid()
	}
	return b, nil
}

func str(v any) string { s, _ := v.(string); return s }

// Reject duplicate keys like the original wire codec, including in nested
// payloads. The usual json.Unmarshal would keep the last value.
func readValue(d *json.Decoder) (any, error) {
	t, err := d.Token()
	if err != nil {
		return nil, invalid()
	}
	switch t {
	case json.Delim('{'):
		m := object{}
		for d.More() {
			k, err := d.Token()
			key, ok := k.(string)
			if _, seen := m[key]; err != nil || !ok || seen {
				return nil, invalid()
			}
			m[key], err = readValue(d)
			if err != nil {
				return nil, err
			}
		}
		if end, err := d.Token(); err != nil || end != json.Delim('}') {
			return nil, invalid()
		}
		return m, nil
	case json.Delim('['):
		a := []any{}
		for d.More() {
			v, err := readValue(d)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		if end, err := d.Token(); err != nil || end != json.Delim(']') {
			return nil, invalid()
		}
		return a, nil
	default:
		return t, nil
	}
}

func decode(b []byte) (frame, error) {
	if !utf8.Valid(b) || !json.Valid(b) {
		return frame{}, invalid()
	}
	d := json.NewDecoder(bytes.NewReader(b))
	v, err := readValue(d)
	m, _ := v.(object)
	if err != nil || len(m) != 5 || m["v"] != float64(1) {
		return frame{}, invalid()
	}
	p, _ := m["payload"].(object)
	ts, _ := m["timestamp"].(float64)
	if str(m["id"]) == "" || str(m["type"]) == "" || p == nil || ts <= 0 || ts > 1<<53-1 || ts != float64(int64(ts)) {
		return frame{}, invalid()
	}
	return frame{1, str(m["id"]), str(m["type"]), int64(ts), p}, nil
}

func decodeMessage(b []byte) (frame, error) {
	if len(b) == 0 || b[0] != 'D' {
		return decode(b)
	}
	if len(b) < 12 || string(b[:8]) != "DSHRD\x01\x00\x00" {
		return frame{}, invalid()
	}
	n := int(binary.BigEndian.Uint32(b[8:12]))
	if n < 1 || n > 4096 || len(b) <= 12+n || len(b)-12-n > 1<<20 {
		return frame{}, invalid()
	}
	f, err := decode(b[12 : 12+n])
	m, _ := f.Payload["result"].(object)
	if _, exists := m["data"]; err != nil || f.Type != "rpc.response" || m["kind"] != "workspace.binary.chunk" || exists {
		return frame{}, invalid()
	}
	m["data"] = b[12+n:]
	return f, nil
}
