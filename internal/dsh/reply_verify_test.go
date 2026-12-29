package dsh

import (
	"errors"
	"testing"
)

func TestReplyVerifier(t *testing.T) {
	event := func(seq int, kind string, data object) object {
		return object{"event": object{"seq": float64(seq), "type": kind, "data": data}}
	}
	marker := func(seq int) object { return event(seq, "session/end-seed", object{"inherited": true}) }
	message := func(seq int) object {
		return event(seq, "user/message", object{"role": "user", "source": object{"kind": "user"}})
	}
	source := event(0, "session/start", object{"time": 1})
	parent := []any{source, event(1, "turn/start", nil), event(2, "step/start", nil), message(3)}
	child := []any{source, marker(1), event(2, "turn/start", nil), message(3), message(4)}
	prove := func(records []any) replyProof {
		t.Helper()
		p, err := proveReplyHistory(records, int64(len(records)-1))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	loc := replyLocation{"/work", "alpha"}
	v := &ReplyVerifier{
		locations: map[string]replyLocation{"a": loc, "b": loc},
		history:   map[string]replyProof{"a": prove(parent), "b": prove(child)},
	}
	check := func(prompt int64, want bool, first int64) {
		t.Helper()
		seq, ok, err := v.Match(t.Context(), "a", prompt, "b")
		if err != nil || ok != want || ok && (first < 0 && seq != nil || first >= 0 && (seq == nil || *seq != first)) {
			t.Fatal("incorrect inherited prompt match", err)
		}
	}
	check(3, true, 3)
	check(2, false, 0)
	for _, other := range []replyLocation{{"/different", "alpha"}, {"/work", "beta"}, {"/work", ""}} {
		v.locations["b"] = other
		check(3, false, 0)
	}
	v.locations["a"] = replyLocation{cwd: "/work"}
	check(3, true, 3)
	v.locations["b"] = replyLocation{cwd: "/different"}
	check(3, false, 0)
	v.locations["a"] = loc
	delete(v.locations, "b")
	check(3, false, 0)
	v.locations["b"] = loc
	v.history["b"] = prove(child[:2])
	check(3, true, -1)
	for _, unrelated := range [][]any{
		parent,
		{event(0, "session/start", object{"time": 2}), marker(1), message(2)},
		{source, event(1, "session/end-seed", object{}), message(2)},
		append(child, marker(5), message(6)),
	} {
		v.history["b"] = prove(unrelated)
		check(3, false, 0)
	}
	for _, broken := range [][]any{parent[1:], {source, message(2)}, {source, source}} {
		if _, err := proveReplyHistory(broken, int64(len(broken)-1)); !errors.Is(err, errGap) {
			t.Fatal("accepted an unverified prefix")
		}
	}
}
