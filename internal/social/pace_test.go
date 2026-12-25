package social

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func autoFields(p *phone, days int, ch args) args {
	return args{"fishId": p.id, "days": days, "consent": true, "channel": ch, "lang": "en"}
}

func TestPaceOwnershipAndConsent(t *testing.T) {
	p := newPhone(t, "http://invalid.example", new(string))
	if p.run("state", nil)["visitDays"] != 0 {
		t.Fatal("manual should be the default")
	}
	for _, days := range []any{nil, -1, 31, 2.2, "3"} {
		p.wantError("pace", args{"fishId": p.id, "days": days}, "social/invalid")
	}
	p.wantError("pace", args{"days": 3}, "social/stale")
	p.wantError("pace", args{"fishId": "other", "days": 3}, "social/stale")
	p.run("pace", args{"fishId": p.id, "days": 30})
	p.wantError("autoSync", args{"fishId": p.id, "days": 30}, "social/invalid")
	p.wantError("autoSync", args{"fishId": p.id, "days": 0, "consent": true}, "social/invalid")
	p.wantError("autoSync", args{"fishId": "other", "days": 30, "consent": true}, "social/stale")
	p.wantError("autoSync", autoFields(p, 1, nil), "social/stale")
	p.vault.fail = true
	p.wantError("pace", args{"fishId": p.id, "days": 0}, "social/storage")
	p.vault.fail = false
	p.Porch = &Porch{Store: p.vault, Client: p.Client}
	if r := p.run("autoSync", autoFields(p, 30, nil)); r["visitDays"] != 30 || r["autoVisited"] != false {
		t.Fatal("missing card or lost schedule")
	}
	if r := p.run("pace", args{"fishId": p.id, "days": 0}); r["visitDays"] != 0 {
		t.Fatal("did not disable automatic visits")
	}
	p.wantError("autoSync", autoFields(p, 30, nil), "social/stale")
	p.vault.data = nil
	p.wantError("autoSync", autoFields(p, 30, nil), "social/stale")
	p.wantError("pace", args{"fishId": p.id, "days": 1}, "social/stale")
	if p.vault.data != nil {
		t.Fatal("old approval recreated the porch")
	}
}

func TestPaceLocalDatesAndClock(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 3, 8, 0, 30, 0, 0, loc)
	p := newPhone(t, "http://invalid.example", new(string))
	s, err := p.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.VisitDays = 1
	s.VisitClock = start.UnixMilli()
	if due, err := s.due(start.Add(22 * time.Hour)); err != nil || due {
		t.Fatal("left on same local day")
	}
	tomorrow := start.AddDate(0, 0, 1)
	if tomorrow.Sub(start) != 23*time.Hour {
		t.Fatal("expected DST transition")
	}
	if due, err := s.due(tomorrow); err != nil || !due {
		t.Fatal("DST blocked the next civil day")
	}
	s.VisitDays = 3
	_, peer := testCard(t, "River")
	s.pair(peer, 1)
	n := s.Neighbors[peer.Card.FishID]
	n.Trips.add(tomorrow)
	n.LastVisitAt = tomorrow.UnixMilli()
	s.VisitClock = 0 // Legacy record
	if due, err := s.due(start); err != nil || due {
		t.Fatal("clock rollback sent an outing")
	}
	s, err = p.open(t.Context())
	if err != nil || s.VisitClock != start.UnixMilli() || s.Neighbors[peer.Card.FishID].Trips.today(tomorrow) != 1 {
		t.Fatal("clock changed admission day")
	}
	if due, err := s.due(start.AddDate(0, 0, 2)); err != nil || due {
		t.Fatal("custom interval ignored")
	}
	if due, err := s.due(start.AddDate(0, 0, 3)); err != nil || !due {
		t.Fatal("clock did not resume")
	}
}

func TestPaceCandidates(t *testing.T) {
	p := newPhone(t, "http://invalid.example", new(string))
	s, err := p.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var peers []*neighbor
	for i := range 6 {
		_, peer := testCard(t, "Fish")
		s.pair(peer, int64(i+1))
		peers = append(peers, s.Neighbors[peer.Card.FishID])
	}
	peers[0].LastVisitAt, peers[1].LastVisitAt = 300, 100
	s.Blocked[peers[2].Peer.Card.FishID] = true
	peers[3].Trips.add(now)
	peers[5].Pinned = 123
	got := s.candidates(now)
	if len(got) != 4 || got[0] != peers[4] || got[1] != peers[5] || got[2] != peers[1] || got[3] != peers[0] {
		t.Fatal("unexpected automatic visit order or daily quota")
	}
}

func TestPaceWorker(t *testing.T) {
	a, b := pairPhones(t)
	b.run("hidden", args{"on": true})
	var clip string
	a.CopyInvite = func(s string) bool { clip = s; return true }
	c := newPhone(t, a.Client.origin, &clip)
	c.publish("Rain")
	a.run("invite", nil)
	c.run("preview", nil)
	c.run("accept", args{"fishId": a.id})
	a.sync()
	c.sync()
	ch, calls := modelServer(t,
		`{"text":"Hello.","giftName":"Pond water"}`,
		`{"text":"Welcome.","giftName":"Sand"}`,
		`{"text":"Thank you."}`,
		`{"text":"See you."}`,
		`{"reportForOwner":["Lots of sand."]}`,
		`{"reportForOwner":["A nice day."]}`,
		`{"text":"A new day.","giftName":"Tea"}`,
	)
	const example = "test-ephemeral-model-credential"
	ch["key"] = example
	a.run("pace", args{"fishId": a.id, "days": 1})
	in := autoFields(a, 1, ch)
	in["note"] = "not an automatic note"
	if a.run("sync", in)["autoVisited"] == true || calls.Load() != 0 {
		t.Fatal("plain sync invoked a model")
	}
	start := time.Now()
	now := start
	a.now = func() time.Time { return now }
	state := a.run("autoSync", in)
	if state["autoVisited"] != true || calls.Load() != 1 || len(state["visits"].([]args)) != 1 {
		t.Fatal("missing visit")
	}
	v := state["visits"].([]args)[0]
	if v["peer"].(Card).FishID != c.id || v["note"] != "" || bytes.Contains(a.vault.data, []byte(example)) {
		t.Fatal("unapproved visit target, note or stored credential")
	}
	if a.run("autoSync", in)["autoVisited"] != false || calls.Load() != 1 {
		t.Fatal("left twice")
	}
	for i, p := range []*phone{c, a, c, a, c} {
		phase := "active"
		if i >= 3 {
			phase = "closed"
			now = start.AddDate(0, 0, 1)
		}
		visit := p.visit(phase, min(i+1, 4))
		p.run("continue", args{"channel": ch, "id": visit["id"]})
	}
	a.Porch = &Porch{Store: a.vault, Client: a.Client, now: func() time.Time { return now }}
	state = a.run("autoSync", in)
	if state["autoVisited"] != false || calls.Load() != 6 {
		t.Fatal("admission time used as completion time")
	}
	for _, peer := range state["neighbors"].([]args) {
		if peer["card"].(Card).FishID == c.id && (peer["lastVisitAt"] != start.UnixMilli() || peer["visitsToday"] != 0) {
			t.Fatal("quota moved to completion day")
		}
	}
	b.run("hidden", args{"on": false})
	now = now.AddDate(0, 0, 1)
	state = a.run("autoSync", in)
	if state["autoVisited"] != true || calls.Load() != 7 || state["visits"].([]args)[0]["peer"].(Card).FishID != b.id {
		t.Fatal("did not choose unvisited neighbor")
	}
	now = now.Add(25 * time.Hour)
	state = a.run("autoSync", in)
	if state["autoVisited"] != false || state["visits"].([]args)[0]["phase"] != "fallback" || calls.Load() != 7 {
		t.Fatal("expired visit auto-replied")
	}
}

func TestPaceRecheckDuringReadsAndGeneration(t *testing.T) {
	for _, stage := range []string{"mail", "card", "model"} {
		t.Run(stage, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var models, deliveries atomic.Int32
			_, peer := testCard(t, "Neighbor")
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				step := "mail"
				switch {
				case strings.HasSuffix(r.URL.Path, "/card"):
					step = "card"
				case strings.HasSuffix(r.URL.Path, "/chat/completions"):
					step = "model"
					models.Add(1)
				case r.Method == "POST":
					deliveries.Add(1)
					return
				}
				if stage == step {
					close(entered)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				switch step {
				case "card":
					io.WriteString(w, peer.Canonical)
				case "model":
					w.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(w).Encode(args{"choices": []args{{"message": args{"content": `{"text":"Hi!","giftName":"Tea"}`}}}})
				default:
					io.WriteString(w, `{"frames":[]}`)
				}
			}))
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			p := newPhone(t, server.URL, new(string))
			s, err := p.open(ctx)
			if err != nil {
				t.Fatal(err)
			}
			own, err := SignCard(s.self, Card{FishID: p.id}, 12345)
			if err != nil {
				t.Fatal(err)
			}
			s.Card = &own
			s.pair(peer, 1)
			s.VisitDays = 1
			if err := s.save(); err != nil {
				t.Fatal(err)
			}
			in := autoFields(p, 1, args{"endpoint": server.URL + "/v1", "model": "local"})
			result := make(chan error, 1)
			go func() { _, err := p.Run(ctx, "autoSync", in); result <- err }()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal("lookup did not start")
			}
			if stage == "model" {
				if p.run("autoSync", in)["autoVisited"] != false {
					t.Fatal("duplicate automatic start")
				}
				p.wantError("visit", args{"fishId": peer.Card.FishID, "gift": "none", "channel": in["channel"]}, "social/outingUnderway")
			}
			p.run("pace", args{"fishId": p.id, "days": 0})
			close(release)
			if err := <-result; err != errStale {
				t.Fatal("obsolete outing committed", err)
			}
			if models.Load() > 1 || stage != "model" && models.Load() != 0 || deliveries.Load() != 0 || len(p.run("state", nil)["visits"].([]args)) != 0 {
				t.Fatal("obsolete authorization sent mail or advanced quota")
			}
		})
	}
}

func TestPaceSyncFailureAndInvalidCard(t *testing.T) {
	a, b := pairPhones(t)
	a.run("pace", args{"fishId": a.id, "days": 1})
	ch, calls := modelServer(t)
	in := autoFields(a, 1, ch)
	a.run("hidden", args{"on": true})
	if a.run("autoSync", in)["autoVisited"] != false {
		t.Fatal("hidden owner went out")
	}
	a.run("hidden", args{"on": false})
	worker := a.Client
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/card") {
			t.Error("queried a card with an unsynced mailbox")
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer broken.Close()
	a.Client = NewClient(broken.URL)
	if state, err := a.Run(t.Context(), "autoSync", in); err != nil || state["issue"] != "social/offline" || state["autoVisited"] != false {
		t.Fatal("ignored mailbox failure", err)
	}
	a.Client = worker
	s, err := a.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Neighbors[b.id].Peer.Card.FishName = "Modified"
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	a.wantError("autoSync", in, "social/cardInvalid")
	s.Card.Card.FishID = b.id
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	a.wantError("autoSync", in, "social/cardInvalid")
	if calls.Load() != 0 {
		t.Fatal("model called without authorization")
	}
}

func TestPaceOnlyNeighborGoneAllowsAnotherCandidate(t *testing.T) {
	_, first := testCard(t, "First")
	_, second := testCard(t, "Second")
	var lookedUp atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/mail") {
			io.WriteString(w, `{"frames":[]}`)
			return
		}
		lookedUp.Add(1)
		if !strings.Contains(r.URL.Path, first.Card.FishID) {
			t.Error("visited a second neighbor after failure")
		}
		io.WriteString(w, first.Canonical)
	}))
	defer server.Close()
	p := newPhone(t, server.URL, new(string))
	s, err := p.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	card, err := SignCard(s.self, Card{FishID: p.id}, 12345)
	if err != nil {
		t.Fatal(err)
	}
	s.Card = &card
	s.pair(first, 1)
	s.pair(second, 2)
	s.VisitDays = 1
	if err := s.save(); err != nil {
		t.Fatal(err)
	}
	ch, calls := modelServer(t, `{"text":""}`)
	p.wantError("autoSync", autoFields(p, 1, ch), "social/visitFailed")
	state := p.sync()
	if calls.Load() != 1 || lookedUp.Load() != 1 || len(state["visits"].([]args)) != 0 || state["neighbors"].([]args)[1]["visitsToday"] != 0 {
		t.Fatal("model failure advanced the schedule or retried")
	}
}
