package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Swkings/dsh-Go/internal/dsh"
	"github.com/Swkings/dsh-Go/internal/gateway"
	"github.com/Swkings/dsh-Go/internal/mobile"
)

func petBook(t *testing.T) (*Service, []gateway.Computer) {
	t.Helper()
	// These in-memory records have no network endpoints or usable keys.
	data, err := json.Marshal(map[string]any{
		"DeviceKey": map[string][]byte{"Private": make([]byte, 32), "Public": make([]byte, 32)},
		"Hosts": []map[string]any{
			{"Name": "private current", "Peer": bytes.Repeat([]byte{1}, 32)},
			{"Name": "private one", "Peer": bytes.Repeat([]byte{2}, 32)},
			{"Name": "private two", "Peer": bytes.Repeat([]byte{3}, 32)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{client: &dsh.Client{}, connectionGeneration: 7, computers: &memoryStore{data: data}}
	rows, err := s.SavedComputers()
	if err != nil || len(rows) != 3 {
		t.Fatal("invalid fixture")
	}
	s.tunnel = &gateway.Session{ComputerID: rows[0].ID}
	return s, rows
}

func TestPetComputers(t *testing.T) {
	s, rows := petBook(t)
	var event map[string]any
	s.emit = func(topic string, v any) {
		if topic != "pet:computer" || event != nil {
			t.Fatal("unexpected pet event")
		}
		event = v.(map[string]any)
	}
	ask := func(req mobile.PetAskRequest) mobile.PetAskReply { return s.petAsk(t.Context(), req) }
	key := ask(mobile.PetAskRequest{Action: "new"}).Offer
	list := mobile.PetAskRequest{Action: "computers", Offer: key}
	pick := mobile.PetAskRequest{Action: "chooseComputer", Offer: key, Index: 0}
	if key == "" || ask(pick).Issue != "invalid" {
		t.Fatal("accepted a choice before the list was shown")
	}
	got := ask(list)
	data, _ := json.Marshal(got)
	if got.Issue != "" || !slices.Equal(got.Computers, []string{rows[1].ID, rows[2].ID}) || bytes.Contains(data, []byte("private")) {
		t.Fatal("wrong saved-computer projection")
	}
	for _, i := range []int{-1, 2} {
		pick.Index = i
		if ask(pick).Issue != "invalid" {
			t.Fatal("invalid index was accepted")
		}
	}
	if err := s.ForgetComputer(rows[1].ID); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ask(list).Computers, got.Computers) {
		t.Fatal("menu order changed within one offer")
	}
	pick.Index = 1
	if ask(pick).Issue != "" || event["connection"] != "7" || event["id"] != rows[2].ID || len(event) != 4 ||
		event["until"].(int64) <= time.Now().UnixMilli() || s.connectionGeneration != 7 {
		t.Fatal("choice should hand off only the selected identity, without switching")
	}
	if ask(pick).Issue != "stale" || ask(list).Issue != "stale" || ask(mobile.PetAskRequest{Action: "send", Offer: key}).Issue != "stale" {
		t.Fatal("old question window remained usable")
	}
	id := rows[2].ID
	ticket := event["ticket"].(string)
	if ticket == "" || ticket == key {
		t.Fatal("missing separate confirmation")
	}
	for _, other := range [][2]string{{ticket, rows[1].ID}, {key, id}} {
		if _, err := s.ConnectPetComputer(t.Context(), other[0], other[1]); !errors.Is(err, errPairChanged) {
			t.Fatal("wrong confirmation accepted")
		}
	}
	if err := s.ForgetComputer(id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConnectPetComputer(t.Context(), ticket, id); err == nil || err.Error() != "gateway/not-paired" {
		t.Fatal("did not re-read the saved peer")
	}
	if _, err := s.ConnectPetComputer(t.Context(), ticket, id); !errors.Is(err, errPairChanged) {
		t.Fatal("failed attempt replayed")
	}
	if s.connectionGeneration != 7 {
		t.Fatal("failed pairing replaced the original connection")
	}
}

func TestPetComputerRetired(t *testing.T) {
	for _, action := range []string{"close", "changed", "expired", "reopen", "unavailable"} {
		t.Run(action, func(t *testing.T) {
			s, _ := petBook(t)
			s.emit = func(string, any) {}
			ask := func(action, key string) mobile.PetAskReply {
				return s.petAsk(t.Context(), mobile.PetAskRequest{Action: action, Offer: key})
			}
			key := ask("new", "").Offer
			if action == "unavailable" {
				s.computers = &memoryStore{data: []byte("bad")}
				if reply := ask("computers", key); reply.Issue != "failed" || len(reply.Computers) > 0 {
					t.Fatal("invalid book became usable")
				}
				return
			}
			ask("computers", key)
			if action == "close" {
				ask("close", key)
				if ask("chooseComputer", key).Issue != "stale" {
					t.Fatal("accepted late tap")
				}
				return
			}
			ask("chooseComputer", key)
			choice := s.petAsks.computer
			switch action {
			case "changed":
				s.connectionGeneration++
			case "expired":
				choice.until = time.Now()
			case "reopen":
				ask("new", "")
			}
			if _, err := s.ConnectPetComputer(t.Context(), choice.ticket, choice.id); !errors.Is(err, errPairChanged) {
				t.Fatal("retired confirmation acted")
			}
		})
	}
}

func TestPetComputerEngine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	s, link := pairFixture(t, ctx)
	s.computers = &memoryStore{}
	paired, err := s.ConnectPair(ctx, link, "Test device", "", true)
	if err != nil || !paired.DSH {
		t.Fatal("test gateway not paired")
	}
	saved, err := s.SavedComputers()
	if err != nil || len(saved) != 1 {
		t.Fatal("missing saved peer")
	}
	var event map[string]any
	s.emit = func(topic string, v any) {
		if topic == "pet:computer" {
			event = v.(map[string]any)
		}
	}
	before := promptHost(t, s, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request to old host") })
	key := s.petAsk(ctx, mobile.PetAskRequest{Action: "new"}).Offer
	list := s.petAsk(ctx, mobile.PetAskRequest{Action: "computers", Offer: key})
	if !slices.Equal(list.Computers, []string{saved[0].ID}) {
		t.Fatal("saved peer not offered")
	}
	if s.petAsk(ctx, mobile.PetAskRequest{Action: "chooseComputer", Offer: key, Index: 0}).Issue != "" || event["connection"] != before {
		t.Fatal("missing handoff")
	}
	if now, _ := s.PromptConnection(); now != before {
		t.Fatal("switched without confirmation")
	}
	ticket := event["ticket"].(string)
	next, err := s.ConnectPetComputer(ctx, ticket, saved[0].ID)
	if err != nil || next.Name != paired.Name || next.DSH != paired.DSH {
		t.Fatal("could not reconnect to the confirmed computer")
	}
	if paired.PairTarget == "" || next.PairTarget == "" || next.PairTarget == paired.PairTarget {
		t.Fatal("confirmed computer switch did not rotate the saved pairing target")
	}
	if _, err := s.ReconnectPair(ctx, paired.PairTarget); !errors.Is(err, errPairChanged) {
		t.Fatal("stale pairing target survived the confirmed switch")
	}
	if now, err := s.PromptConnection(); err != nil || now == before {
		t.Fatal("connection not replaced")
	}
	if _, err := s.Sessions(ctx); err != nil {
		t.Fatal("missing session list on selected host")
	}
	if _, err := s.ConnectPetComputer(ctx, ticket, saved[0].ID); !errors.Is(err, errPairChanged) {
		t.Fatal("replayed switch")
	}
	key = s.petAsk(ctx, mobile.PetAskRequest{Action: "new"}).Offer
	if list = s.petAsk(ctx, mobile.PetAskRequest{Action: "computers", Offer: key}); list.Issue != "" || len(list.Computers) != 0 {
		t.Fatal("current computer should be excluded")
	}
}
