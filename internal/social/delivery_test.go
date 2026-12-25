package social

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestPorchOfflinePublicationAndPulse(t *testing.T) {
	var online atomic.Bool
	var posts, gets, deletes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ocean/v1/pulse":
			data, _ := io.ReadAll(r.Body)
			if len(data) != 0 || r.Header.Get("X-Fish-Key") != "" || r.Header.Get("X-Fish-Sig") != "" {
				t.Error("pulse must be anonymous")
			}
			if r.Method == "POST" {
				posts.Add(1)
			} else {
				gets.Add(1)
			}
			if !online.Load() {
				w.WriteHeader(503)
				return
			}
			io.WriteString(w, `{"online":2,"today":5}`)
		default:
			if !online.Load() {
				w.WriteHeader(503)
				return
			}
			switch r.Method {
			case "GET":
				io.WriteString(w, `{"frames":[]}`)
			case "DELETE":
				deletes.Add(1)
			case "PUT":
				data, _ := io.ReadAll(r.Body)
				card, err := VerifyCard(string(data))
				if err != nil || card.Card.FishName != "Latest" {
					t.Error("older pending revision was published")
				}
			}
		}
	}))
	defer server.Close()
	p := newPhone(t, server.URL, new(string))
	now := time.Now()
	p.now = func() time.Time { return now }
	for _, name := range []string{"First", "Latest"} {
		out, err := p.Run(t.Context(), "publish", args{"card": Card{FishName: name}})
		if err != nil || out["issue"] != "social/offline" || out["hostingPending"] != true {
			t.Fatal("lost pending publication")
		}
	}
	p.wantError("invite", nil, "social/neighborGone")
	online.Store(true)
	if p.sync()["hostingPending"] != false {
		t.Fatal("pending publication was not retried")
	}
	p.wantError("pulse", nil, "social/invalid")
	p.run("sharePulse", args{"on": true})
	online.Store(false)
	p.wantError("pulse", nil, "social/offline")
	online.Store(true)
	p.run("pulse", nil)
	now = now.Add(180 * time.Second)
	p.run("pulse", nil)
	p.Porch = &Porch{Store: p.vault, Client: p.Client, now: p.now}
	now = now.Add(5 * time.Hour)
	p.run("pulse", nil)
	if posts.Load() != 2 || gets.Load() != 2 {
		t.Fatal("heartbeat re-posted after loss or restart")
	}
	p.run("hidden", args{"on": true})
	p.publish("Only local")
	p.wantError("pulse", nil, "social/neighborGone")
	if deletes.Load() != 1 {
		t.Fatal("card was not withdrawn")
	}
}

func TestPorchHiddenInviteAndExpiry(t *testing.T) {
	origin := mailbox(t)
	var clipboard string
	a, b := newPhone(t, origin, &clipboard), newPhone(t, origin, &clipboard)
	now := time.Now()
	a.now = func() time.Time { return now }
	a.publish("Tide")
	b.publish("Ripple")
	a.run("invite", nil)
	b.run("preview", nil)
	b.run("accept", args{"fishId": a.id})
	a.run("hidden", args{"on": true})
	a.publish("Hidden")
	if len(a.sync()["neighbors"].([]args)) != 0 {
		t.Fatal("paired while hidden")
	}
	if len(b.sync()["pendingPairs"].([]args)) != 1 {
		t.Fatal("unexpected hidden reply")
	}
	now = now.Add(31 * time.Minute)
	a.run("hidden", args{"on": false})
	a.sync()
	pending := b.sync()["pendingPairs"].([]args)
	if len(pending) != 1 || pending[0]["refused"] != "inviteExpired" {
		t.Fatal("missing invite refusal")
	}
	b.run("dismiss", args{"fishId": a.id})
	now = now.Add(-31 * time.Minute)
	b.run("preview", nil)
	b.run("accept", args{"fishId": a.id})
	a.sync()
	if len(b.sync()["neighbors"].([]args)) != 0 {
		t.Fatal("clock rollback revived expired invite")
	}
}

func TestPorchVisitReviewAndDeadline(t *testing.T) {
	a, b := pairPhones(t)
	now := time.Now()
	a.now = func() time.Time { return now }
	ch, calls := modelServer(t, `{"text":"Good afternoon."}`, `{"text":"Welcome!","giftName":"Book"}`)
	in := args{"fishId": b.id, "gift": "none", "channel": ch}
	b.publish("New card")
	a.wantError("visit", in, "social/stale")
	if calls.Load() != 0 {
		t.Fatal("new card leaked to model without review")
	}
	a.run("visit", in)
	v := b.visit("active", 1)
	b.run("continue", args{"id": v["id"], "channel": ch})
	now = now.Add(25 * time.Hour)
	v = a.visit("fallback", 2)
	if v["transcript"].([]line)[1].Text != "Welcome!" {
		t.Fatal("discarded a timely reply during an offline interval")
	}
	a.run("cancelVisit", args{"id": v["id"]})
	if len(a.sync()["visits"].([]args)) != 0 {
		t.Fatal("cancelled visit reappeared")
	}
}

func TestPorchRetryOutboxAndDuplicatePair(t *testing.T) {
	origin := mailbox(t)
	var clipboard string
	a, b := newPhone(t, origin, &clipboard), newPhone(t, origin, &clipboard)
	a.publish("Cloud")
	b.publish("Lake")
	a.run("invite", nil)
	b.run("preview", nil)
	b.Client = NewClient("http://invalid.example")
	out, err := b.Run(t.Context(), "accept", args{"fishId": a.id})
	if err != nil || out["issue"] != "social/offline" || out["outbox"] != 1 {
		t.Fatal("failed pair lost")
	}
	var saved record
	if json.Unmarshal(b.vault.data, &saved) != nil || len(saved.Outbox) != 1 {
		t.Fatal("missing durable pair")
	}
	b.Client = NewClient(origin)
	if b.sync()["outbox"] != 0 {
		t.Fatal("pair retry failed")
	}
	if len(a.sync()["neighbors"].([]args)) != 1 {
		t.Fatal("pair failed")
	}
	a.run("remove", args{"fishId": b.id})
	if err := b.Client.PostMail(t.Context(), a.id, saved.Outbox[0].Frame); err != nil {
		t.Fatal(err)
	}
	if len(a.sync()["neighbors"].([]args)) != 0 {
		t.Fatal("replayed pair restored a removed neighbor")
	}
}

func TestPorchRepeatedPairCannotOvertakeConfirmation(t *testing.T) {
	self, _ := NewIdentity()
	peer, _ := NewIdentity()
	card, _ := SignCard(self, Card{FishID: self.FishID}, 10)
	from, _ := SignCard(peer, Card{FishID: peer.FishID}, 10)
	token := RandomID()
	body := args{"token": token}
	mail := Mail{Kind: "pair", From: from, At: 11, Body: body}
	p := Porch{Store: new(memoryVault), now: time.Now}
	s, err := p.open(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.Card = &card
	s.self = self
	s.Issued[digest(token)] = &issued{Expires: s.now() + inviteLifetime, Guests: make(map[string]bool)}
	if err := s.redeem(mail); err != nil {
		t.Fatal(err)
	}
	if err := s.updateCard(from); err != nil {
		t.Fatal(err)
	}
	if err := s.redeem(mail); err != nil {
		t.Fatal(err)
	}
	if len(s.Outbox) != 2 || s.Outbox[0].PairToken != token || s.Outbox[1].Replace != "card" {
		t.Fatal("duplicate pair moved confirmation behind later mail")
	}
}
