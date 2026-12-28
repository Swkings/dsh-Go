package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestJSONLStateDisabledRoundTrip(t *testing.T) {
	const meta = `{"dshgo":{"other":null},"stateEnabled":true}`
	const history = `{"chat_metadata":` + meta + `,"vendor":null}` + "\n" + `{"mes":"hello"}`
	l, card, id := directorLibrary(t, stateTurnCard, history)
	toggle := func(chat string, enabled bool) {
		t.Helper()
		v := stateRead(t, l, card, chat)
		after, err := l.SetStateEnabled(card, chat, v.Revision, enabled)
		if err != nil || after.AutomaticEnabled != enabled {
			t.Fatal("switch", enabled, err)
		}
	}
	copyChat := func(chat string, disabled bool) string {
		t.Helper()
		raw, err := l.Export(card, chat)
		if err != nil {
			t.Fatal(err)
		}
		line, _, _ := bytes.Cut(raw, []byte("\n"))
		var header fields
		if json.Unmarshal(line, &header) != nil || string(header["chat_metadata"]) != meta || string(header["vendor"]) != "null" ||
			(string(header[stateDisabledHeader]) == "true") != disabled {
			t.Fatal("header or metadata changed", string(line))
		}
		copied, err := l.New(card, "", string(raw))
		if err != nil {
			t.Fatal(err)
		}
		if v := stateRead(t, l, card, copied.ID); !v.CanAutomate || v.AutomaticEnabled == disabled {
			t.Fatal("switch lost on import", v)
		}
		if unchanged, err := l.Export(card, copied.ID); err != nil || !bytes.Equal(raw, unchanged) {
			t.Fatal("read-only export changed the import", err)
		}
		return copied.ID
	}
	toggle(id, false)
	off := copyChat(id, true)
	run, err := l.beginModelTurn(card, off)
	if err != nil {
		t.Fatal(err)
	}
	p, err := run.prepareState("normal")
	run.end()
	if err != nil || p != nil {
		t.Fatal("disabled chat prepared state", err)
	}
	toggle(off, true)
	copyChat(off, false)
	if original, err := l.Original(card, id); err != nil || string(original) != history {
		t.Fatal("original overwritten", err)
	}
}

func TestJSONLStateHeaderConflict(t *testing.T) {
	for _, foreign := range []string{`null`, `"true"`, `{"v":1}`} {
		history := `{"chat_metadata":null,"` + stateDisabledHeader + `":` + foreign + `}` + "\n" + `{"mes":"hello"}`
		l, card, id := directorLibrary(t, stateTurnCard, history)
		v := stateRead(t, l, card, id)
		if !v.AutomaticEnabled {
			t.Fatal("foreign setting interpreted as opt-out")
		}
		off, err := l.SetStateEnabled(card, id, v.Revision, false)
		if err != nil {
			t.Fatal(err)
		}
		if out, err := l.Export(card, id); !errors.Is(err, errStateHeaderConflict) || out != nil {
			t.Fatal("overwrote foreign header", err)
		}
		if _, err := l.SetStateEnabled(card, id, off.Revision, true); err != nil {
			t.Fatal(err)
		}
		if out, err := l.Export(card, id); err != nil || string(out) != history+"\n" {
			t.Fatal("failed export damaged metadata", err)
		}
	}
}
