package dsh

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/remote"
)

const (
	signalGen   = "11111111-1111-4111-8111-111111111111"
	signalCap   = `{"v":1,"generation":"` + signalGen + `","available":true,"reason":null,"kinds":["run.result"],"maxEventBytes":1024,"replay":false,"counts":false,"devicePower":{"available":false},"notifications":{"available":false}}`
	signalHello = "event: companion/ready\ndata: " + `{"v":1,"generation":"` + signalGen + `"}` + "\n\n"
)

func TestCompanionSignalVectors(t *testing.T) {
	if runEventID("s-a", "call-a", 4) != "1Nkrc5fNYeUTTM3EcLZu5UejjHgxV2wvVVa_fuu8u-M" ||
		runEventID("会话🐱", "调用🐈", 4) != "dZpCecXPIcz0IaFh3B6KpgQdp1UmQcFMR9hN74PSSps" {
		t.Fatal("Node event IDs do not match")
	}
	var vectors struct {
		Generation string
		Cases      []struct {
			Name     string
			Valid    bool
			Source   json.RawMessage
			Metadata object
		}
	}
	data, err := os.ReadFile("../../packages/dsh_client/test/fixtures/companion_signal_results.json")
	if err != nil || json.Unmarshal(data, &vectors) != nil || len(vectors.Cases) != 18 {
		t.Fatal("missing Dart/Node signal vectors")
	}
	for _, tc := range vectors.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			var source object
			if err := json.Unmarshal(tc.Source, &source); err != nil {
				t.Fatal(err)
			}
			seq, _ := integer(source["seq"])
			id := runEventID(str(source["sessionId"]), str(source["callId"]), seq)
			delete(tc.Metadata, "v")
			raw, err := json.Marshal(object{"v": 1, "id": id, "generation": vectors.Generation, "source": tc.Source, "payload": tc.Metadata})
			if err != nil {
				t.Fatal(err)
			}
			f := signalFrame{ready: true, generation: vectors.Generation}
			lines := []string{"id: " + id + "\n", "event: companion/run-result\n", "data: " + string(raw) + "\n", "\n"}
			var run *signalRun
			for _, line := range lines {
				run, _, err = f.line([]byte(line))
				if err != nil {
					break
				}
			}
			if (err == nil && run != nil) != tc.Valid {
				t.Fatal("wire validation differs from Dart and bridge")
			}
		})
	}
	for _, id := range []string{`\ud800`, `\udc00`, `\ud800\u0061`} {
		if signalDocument([]byte(`{"v":1,"id":"`+id+`"}`)) != nil {
			t.Error("invalid Unicode identifier accepted")
		}
	}
	if signalDocument([]byte(`{"v":1,"id":"\\ud800\ud83d\udc31"}`)) == nil {
		t.Error("escaped or paired Unicode rejected")
	}
}

func TestCompanionSignalCapabilities(t *testing.T) {
	for _, patch := range []object{
		{"counts": true}, {"replay": true}, {"maxEventBytes": 2048}, {"notifications": object{"available": true}},
		{"kinds": []string{"run.result", "task.terminal"}}, {"extra": "ignored?"}, {"reason": "secret"}, {"generation": "invalid"},
	} {
		var cap object
		_ = json.Unmarshal([]byte(signalCap), &cap)
		for k, v := range patch {
			cap[k] = v
		}
		data, _ := json.Marshal(cap)
		if _, err := parseSignalCapability(data); !errors.Is(err, errProtocol) {
			t.Fatal("accepted malformed capability")
		}
	}
	for _, tc := range []struct {
		status                    int
		contents, reason, failure string
	}{
		{200, signalCap, "mux-unavailable", ""},
		{200, strings.Replace(signalCap, `true,"reason":null,"kinds":["run.result"]`, `false,"reason":"producer-unavailable","kinds":[]`, 1), "producer-unavailable", ""},
		{404, "Not found\n", "unsupported", ""},
		{404, `{"error":{"code":"companion/not-found"}}`, "unsupported", ""},
		{404, `{"error":{"code":"companion/signals-not-found"}}`, "", "companion/request-failed"},
		{403, "private", "", "companion/forbidden"},
		{200, "oversize", "", "dsh/invalid-response"},
	} {
		c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != signalPath || r.Method != "GET" {
				t.Error("probe created a mux or stream")
			}
			if tc.contents == "oversize" {
				w.Header().Set("Content-Encoding", "gzip")
				gz := gzip.NewWriter(w)
				_, _ = io.WriteString(gz, signalCap+strings.Repeat(" ", 4096))
				_ = gz.Close()
				return
			}
			w.WriteHeader(tc.status)
			_, _ = io.WriteString(w, tc.contents)
		})
		value, err := c.Companion(t.Context(), "signals", nil)
		if tc.failure == "" {
			if err != nil || value["available"] != false || value["reason"] != tc.reason {
				t.Error("capability mismatch", tc.reason, err)
			}
		} else if err == nil || err.Error() != tc.failure {
			t.Error("unrecognized error was hidden or disclosed", err)
		}
		if err := c.WatchCompanionSignals(t.Context(), signalGen, nil); !errors.Is(err, errSignalUnavailable) {
			t.Fatal("subscribed without ready mux")
		}
	}
	for _, c := range []*Client{{paired: true}, {tunnel: &remote.Session{}}} {
		value, err := c.Companion(t.Context(), "signals", nil)
		if err != nil || value["reason"] != "unsupported" {
			t.Fatal("access to owner-only route through delegated connection")
		}
	}
}

func TestCompanionSignalStream(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		ready          bool
		failure        error
	}{
		{"mismatch", strings.Replace(signalHello, signalGen, uuid(), 1), false, errProtocol},
		{"run-before-ready", "event: companion/run-result\ndata: {}\n\n", false, errProtocol},
		{"second-ready", signalHello + signalHello, true, errProtocol},
		{"extra-id", "id: x\n" + signalHello, false, errProtocol},
		{"retry", "retry: 1\n" + signalHello, false, errProtocol},
		{"duplicate-data", "data: {}\n" + signalHello, false, errProtocol},
		{"invalid-utf8", ": invalid\xff\n\n", false, errProtocol},
		{"long-line", strings.Repeat("x", 2049), false, errProtocol},
		{"long-frame", strings.Repeat(": keepalive\n", 350), false, errProtocol},
		{"long-data", "event: companion/ready\ndata: " + strings.Repeat(" ", 1025) + "\n\n", false, errProtocol},
		{"unavailable", ": keepalive\r\n\r\n" + signalHello + "event: companion/unavailable\ndata: " + `{"v":1,"generation":"` + signalGen + `","reason":"engine-unavailable"}` + "\n\n", true, errSignalUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var opens atomic.Int32
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case signalPath:
					io.WriteString(w, signalCap)
				case signalPath + "/stream":
					opens.Add(1)
					if r.Method != "GET" || r.Header.Get("Accept") != "text/event-stream" {
						t.Error("not authenticated SSE")
					}
					w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
					io.WriteString(w, tc.response)
				default:
					t.Error("unexpected route")
				}
			})
			c.mux = &mux{ready: make(chan struct{}), done: make(chan struct{})}
			close(c.mux.ready)
			if err := c.WatchCompanionSignals(t.Context(), uuid(), nil); !errors.Is(err, errSignalUnavailable) || opens.Load() != 0 {
				t.Fatal("stale authorization reached stream")
			}
			ready := false
			err := c.WatchCompanionSignals(t.Context(), signalGen, func(event object) {
				if event["type"] != "ready" || ready {
					t.Fatal("unexpected live event")
				}
				ready = true
			})
			if !errors.Is(err, tc.failure) || tc.ready != ready || opens.Load() != 1 {
				t.Error("unexpected data, retry or failure", err)
			}
		})
	}
}

func TestCompanionSignalMuxRetired(t *testing.T) {
	closed := make(chan struct{})
	c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == signalPath {
			io.WriteString(w, signalCap)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, signalHello)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(closed)
	})
	m := &mux{ready: make(chan struct{}), done: make(chan struct{})}
	close(m.ready)
	c.mux = m
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	err := c.WatchCompanionSignals(ctx, signalGen, func(event object) {
		if event["type"] != "ready" {
			t.Fatal("received unauthorized event")
		}
		c.mu.Lock()
		c.mux = nil
		close(m.done)
		c.mu.Unlock()
	})
	if !errors.Is(err, errSignalUnavailable) {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-ctx.Done():
		t.Fatal("subscription survived the mux")
	}
}

func TestCompanionSignalFreshness(t *testing.T) {
	var f signalFeed
	now := time.Now()
	run := func(call string, turn, seq int64) *signalRun {
		return &signalRun{session: "same", call: call, turn: turn, seq: seq, item: object{"id": fmt.Sprint(call, seq)}}
	}
	for i := 0; i < 10; i++ {
		if ok, err := f.add(now, run(strconv.Itoa(i), 1, 1)); !ok || err != nil {
			t.Fatal("first ten reports should be admitted")
		}
	}
	if len(f.slots) != 8 || f.slots[0].call != "2" {
		t.Fatal("did not keep the newest eight")
	}
	if ok, _ := f.add(now, run("9", 1, 1)); ok {
		t.Fatal("accepted duplicate")
	}
	if ok, _ := f.add(now, run("9", 2, 2)); !ok || f.overflow != 1 || len(f.slots) != 0 {
		t.Fatal("throttled update revived prior turn")
	}
	if ok, _ := f.add(now, run("9", 1, 3)); ok {
		t.Fatal("stale turn accepted")
	}
	if ok, _ := f.add(now.Add(time.Minute), run("9", 2, 3)); !ok || len(f.slots) != 1 || f.overflow != 1 {
		t.Fatal("throttle did not roll over")
	}
	f.prune(now.Add(11 * time.Minute))
	if len(f.slots) != 0 {
		t.Fatal("stale report kept")
	}
	f.count = 512
	if _, err := f.add(now, run("10", 3, 4)); !errors.Is(err, errSignalCapacity) {
		t.Fatal("deduplication limit exceeded")
	}
}
