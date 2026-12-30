package wire

import (
	"bytes"
	"errors"
	"testing"

	"github.com/coder/websocket"
)

func TestFragments(t *testing.T) {
	for _, format := range []chunkFormat{dshf, rtch} {
		t.Run(format.magic[:4], func(t *testing.T) {
			encoder := splitter{format: format}
			decoder := joiner{format: format}
			b := bytes.Repeat([]byte{'x'}, format.chunk*2+1)
			var fragments [][]byte
			if err := encoder.each(b, func(v []byte) error { fragments = append(fragments, v); return nil }); err != nil {
				t.Fatal(err)
			}
			if len(fragments) != 3 {
				t.Fatal("wrong fragment count")
			}
			limit := 4 << 20
			if _, err := decoder.add(fragments[1], limit); err == nil {
				t.Fatal("accepted out of order fragment")
			}
			if _, err := decoder.add(fragments[0][:len(fragments[0])-1], limit); err == nil {
				t.Fatal("accepted truncated fragment")
			}
			if _, err := decoder.add(fragments[0], format.chunk); err == nil {
				t.Fatal("accepted oversized message")
			}
			for i, part := range fragments {
				out, err := decoder.add(part, limit)
				if err != nil || i < 2 && out != nil || i == 2 && !bytes.Equal(out, b) {
					t.Fatal("bad fragment reassembly", err)
				}
			}
			if _, err := decoder.add(fragments[2], limit); err == nil {
				t.Fatal("accepted repeated fragment")
			}
		})
	}
}

func TestEnvelope(t *testing.T) {
	for _, bad := range []string{
		`{"id":"i","v":1,"type":"event","timestamp":1,"payload":{"data":{"x":1,"x":2}}}`,
		`{"id":"i","v":1,"type":"event","timestamp":1,"payload":{},"extra":true}`,
		`{"id":"i","v":1,"type":"event","timestamp":1,"payload":{}}{}`,
	} {
		if _, err := decode([]byte(bad)); err == nil {
			t.Fatal("invalid JSON envelope accepted")
		}
	}
	header, _ := newFrame("rpc.response", object{"requestId": "id", "result": object{"kind": "workspace.binary.chunk"}}).encode()
	buf := make([]byte, 12)
	copy(buf, "DSHRD\x01\x00\x00")
	be.PutUint32(buf[8:], uint32(len(header)))
	buf = append(buf, header...)
	if _, err := decodeMessage(buf); err == nil {
		t.Fatal("accepted empty binary chunk")
	}
	out, err := decodeMessage(append(buf, 0, 1, 255))
	if err != nil || !bytes.Equal(out.Payload["result"].(object)["data"].([]byte), []byte{0, 1, 255}) {
		t.Fatal("binary chunk changed")
	}
}

func TestErrorPrivacy(t *testing.T) {
	for _, p := range []object{
		{"code": "AUTH_INVALID", "retryable": false},
		{"code": "AUTH_INVALID", "message": "x", "retryable": 123},
		{"message": "x"},
		{"code": "PRIVATE", "message": "private"},
	} {
		if e, ok := errors.AsType[*Error](rpcError(p)); !ok || e.Remote {
			t.Fatal("malformed RPC error misclassified as explicit refusal")
		}
	}
	for _, code := range []string{"AGENT_BUSY", "INVALID_MESSAGE", "SESSION_NOT_FOUND", "UNSUPPORTED"} {
		e, ok := errors.AsType[*Error](rpcError(object{"code": code, "message": "private"}))
		if !ok || !e.Remote || e.Error() != code {
			t.Fatal("lost explicit compaction refusal")
		}
	}
	refusal, ok := errors.AsType[*Error](rpcError(object{
		"code": "IMPORT_INVALID_HISTORY", "message": "private",
	}))
	if !ok || !refusal.Remote || refusal.Error() != "IMPORT_INVALID_HISTORY" {
		t.Fatal("snapshot rejection lost at the RPC boundary")
	}
	e, ok := errors.AsType[*Error](rpcError(object{
		"code": "SESSION_TRANSFER_WRITE_FAILED", "message": "private", "details": object{"sessionId": "created"},
	}))
	if !ok || !e.Remote || e.Error() != "SESSION_TRANSFER_WRITE_FAILED" || e.Details["sessionId"] != "created" {
		t.Fatal("lost explicit failure details")
	}
	if peerError(object{"code": "PRIVATE", "message": "private"}).Error() != "INVALID_MESSAGE" {
		t.Fatal("untrusted error in response")
	}
	for code, want := range map[websocket.StatusCode]string{4001: "CONNECTION_FAILED", 4002: "AUTH_INVALID", 4003: "CONNECTION_REPLACED", 4004: "DEVICE_REVOKED", 4011: "UNSUPPORTED_VERSION"} {
		if socketError(websocket.CloseError{Code: code, Reason: "private"}).Error() != want {
			t.Fatal("unexpected close reason")
		}
	}
}
