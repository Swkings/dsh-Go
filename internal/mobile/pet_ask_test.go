package mobile

import (
	"context"
	"encoding/json"
	"testing"
)

func TestPetAskExchange(t *testing.T) {
	reply := func(request string) PetAskReply {
		t.Helper()
		var result PetAskReply
		if err := json.Unmarshal(petExchange([]byte(request)), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	if reply(`{"action":"current"}`).Issue != "offline" {
		t.Fatal("unbound native service")
	}
	calls := 0
	unbind := BindPetAsk(func(ctx context.Context, req PetAskRequest) PetAskReply {
		calls++
		if req.Action != "respond" || req.Offer != "view" || req.EventID != "occurrence" || req.Decision != "answer" || req.Index != 0 || req.Text != "🐋海" {
			t.Error("changed request")
		}
		return PetAskReply{Host: "local", Title: "🐋", Pending: &PetPending{Kind: "question", Choices: []string{"海", "空"}}}
	})
	defer unbind()
	for _, raw := range []string{"{", "\xff", `{"action":"respond","decision":"answer"}`, `{"action":"respond","decision":"answer","index":null}`, `{"action":"respond","decision":"answer","index":"0"}`} {
		if reply(raw).Issue != "invalid" {
			t.Fatal("malformed response choice was submitted")
		}
	}
	got := reply(`{"action":"respond","offer":"view","text":"🐋海","eventId":"occurrence","decision":"answer","index":0}`)
	if calls != 1 || got.Title != "🐋" || got.Pending == nil || len(got.Pending.Choices) != 2 || got.Pending.Choices[1] != "空" {
		t.Fatal("failed round trip")
	}
}

func TestPetAskShutdown(t *testing.T) {
	start := make(chan struct{})
	stop := BindPetAsk(func(ctx context.Context, req PetAskRequest) PetAskReply {
		close(start)
		<-ctx.Done()
		return PetAskReply{Offer: "obsolete"}
	})
	defer stop()
	done := make(chan string, 1)
	go func() { done <- string(petExchange([]byte(`{"action":"current"}`))) }()
	<-start
	next := BindPetAsk(func(context.Context, PetAskRequest) PetAskReply { return PetAskReply{New: true} })
	defer next()
	stop()
	if <-done != `{"issue":"stale"}` {
		t.Fatal("retired service replied to native caller")
	}
	if string(petExchange([]byte(`{"action":"new"}`))) != `{"new":true}` {
		t.Fatal("new binding retired with old host")
	}
}
