package dsh

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

func signalDocument(data []byte) object {
	if !utf8.Valid(data) || !json.Valid(data) || !signalScalars(data) {
		return nil
	}
	var doc object
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if decoder.Decode(&doc) != nil || doc["v"] != json.Number("1") {
		return nil
	}
	return doc
}

// encoding/json accepts unpaired UTF-16 escapes and silently changes the ID
// to U+FFFD. json.Valid above already checked the length of each escape.
func signalScalars(data []byte) bool {
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		i++
		if data[i] != 'u' {
			continue
		}
		n, _ := strconv.ParseUint(string(data[i+1:i+5]), 16, 16)
		i += 4
		if !utf16.IsSurrogate(rune(n)) {
			continue
		}
		if !bytes.HasPrefix(data[i+1:], []byte(`\u`)) {
			return false
		}
		next, _ := strconv.ParseUint(string(data[i+3:i+7]), 16, 16)
		if utf16.DecodeRune(rune(n), rune(next)) == utf8.RuneError {
			return false
		}
		i += 6
	}
	return true
}

func signalFields(doc object, fields ...string) bool {
	if len(doc) != len(fields) {
		return false
	}
	for _, field := range fields {
		if _, ok := doc[field]; !ok {
			return false
		}
	}
	return true
}

func signalID(s string) bool {
	return len(s) > 0 && len(s) <= 256 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func signalNumber(v any, min, max int64) (int64, bool) {
	n, _ := v.(json.Number)
	value, err := n.Int64()
	return value, err == nil && value >= min && value <= max
}

// JSON.stringify leaves HTML characters and U+2028/U+2029 untouched. IDs
// already exclude controls, so only quotes and backslashes need escaping.
var signalEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

func runEventID(session, call string, seq int64) string {
	tuple := `["` + signalEscape.Replace(session) + `","` + signalEscape.Replace(call) + `",` + strconv.FormatInt(seq, 10) + "]"
	digest := sha256.Sum256([]byte(tuple))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

// The session and call identify stale reports. Neither belongs in UI events.
type signalRun struct {
	session, call string
	turn, seq     int64
	expires       time.Time
	item          object
}

func decodeRun(doc object, id string) (*signalRun, error) {
	source, p := obj(doc["source"]), obj(doc["payload"])
	if !signalFields(doc, "v", "id", "generation", "source", "payload") || doc["id"] != id ||
		!signalFields(source, "sessionId", "callId", "turn", "step", "seq") ||
		!signalFields(p, "runId", "runKind", "result", "exitCode", "durationMs", "passed", "failed", "skipped") {
		return nil, errProtocol
	}
	const maxSafe = 1<<53 - 1
	session, call := str(source["sessionId"]), str(source["callId"])
	turn, turnOK := signalNumber(source["turn"], 1, maxSafe)
	_, stepOK := signalNumber(source["step"], 1, maxSafe)
	seq, seqOK := signalNumber(source["seq"], 0, maxSafe)
	if !turnOK || !stepOK || !seqOK || !signalID(session) || !signalID(call) || p["runId"] != call || id != runEventID(session, call, seq) {
		return nil, errProtocol
	}
	kind, result := str(p["runKind"]), str(p["result"])
	exit, hasExit := signalNumber(p["exitCode"], -1<<31, 1<<31-1)
	_, hasDuration := signalNumber(p["durationMs"], 0, 604800000)
	if !slices.Contains([]string{"test", "build", "command"}, kind) ||
		!slices.Contains([]string{"succeeded", "failed", "cancelled", "not_run", "unknown"}, result) ||
		(kind == "command" && (result == "succeeded" || result == "failed")) ||
		(result == "succeeded" && (!hasExit || exit != 0)) || (result == "failed" && (!hasExit || exit == 0)) ||
		(!hasExit && p["exitCode"] != nil) || (!hasDuration && p["durationMs"] != nil) ||
		p["passed"] != nil || p["failed"] != nil || p["skipped"] != nil {
		return nil, errProtocol
	}
	return &signalRun{session: session, call: call, turn: turn, seq: seq, item: object{
		"runKind": kind, "result": result, "exitCode": p["exitCode"], "durationMs": p["durationMs"],
	}}, nil
}

type signalFeed struct {
	latest          map[[2]string]int64
	turns           map[string]int64
	count, overflow int
	rate            []time.Time
	slots           []*signalRun
}

func (f *signalFeed) prune(now time.Time) {
	f.slots = slices.DeleteFunc(f.slots, func(s *signalRun) bool { return !now.Before(s.expires) })
}

func (f *signalFeed) add(now time.Time, run *signalRun) (bool, error) {
	key := [2]string{run.session, run.call}
	if seq, ok := f.latest[key]; ok && run.seq <= seq || run.turn < f.turns[run.session] {
		return false, nil
	}
	if f.count >= 512 {
		return false, errSignalCapacity
	}
	if f.latest == nil {
		f.latest = make(map[[2]string]int64)
		f.turns = make(map[string]int64)
	}
	f.latest[key], f.turns[run.session] = run.seq, run.turn
	f.count++
	// Even a throttled new turn invalidates an old success.
	f.slots = slices.DeleteFunc(f.slots, func(s *signalRun) bool {
		return !now.Before(s.expires) || (s.session == run.session && (s.call == run.call || s.turn < run.turn))
	})
	f.rate = slices.DeleteFunc(f.rate, func(at time.Time) bool { return now.Sub(at) >= time.Minute })
	if len(f.rate) >= 10 {
		f.overflow++
	} else {
		f.rate = append(f.rate, now)
		if len(f.slots) == 8 {
			f.slots = slices.Delete(f.slots, 0, 1)
		}
		run.expires = now.Add(10 * time.Minute)
		f.slots = append(f.slots, run)
	}
	return true, nil
}

func (f *signalFeed) snapshot() object {
	items := make([]object, len(f.slots))
	for i, s := range f.slots {
		items[i] = s.item
	}
	return object{"type": "results", "items": items, "overflow": f.overflow}
}
