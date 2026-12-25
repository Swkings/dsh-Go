package tavern

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func worldModel(t *testing.T) (Channel, <-chan string, *atomic.Bool) {
	t.Helper()
	prompts := make(chan string, 1)
	var broken atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Messages []Message }
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Messages) == 0 {
			t.Error("invalid model prompt")
			w.WriteHeader(400)
			return
		}
		prompts <- body.Messages[0].Content
		if broken.Load() {
			w.WriteHeader(503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"next"}}]}`)
	}))
	t.Cleanup(server.Close)
	return Channel{Endpoint: server.URL, Model: "local"}, prompts, &broken
}

func TestWorldGenerateBranchTimers(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"spec":"chara_card_v3","data":{"name":"Bird","creator_notes":"guide","character_book":{"entries":[
		{"id":1,"keys":["harbor"],"content":"LIGHT","enabled":true,"extensions":{"sticky":3,"cooldown":4,"triggers":["normal"]}},
		{"id":2,"constant":true,"content":"RETRY","enabled":true,"extensions":{"triggers":["regenerate"]}},
		{"id":3,"keys":["guide"],"content":"DETAIL","enabled":true,"extensions":{"match_creator_notes":true}},
		{"id":4,"constant":true,"content":"WAIT","enabled":true,"extensions":{"delay":3}},
		{"id":5,"constant":true,"content":"@@activate_only_after 1\n@@activate_only_every 2\nEVEN","enabled":true},
		{"id":6,"constant":true,"content":"@@dont_activate_after_match\nTWICE","enabled":true}
	]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "", `{"user_name":"Guest","chat_metadata":{"custom":"keep"}}
{"is_system":true,"mes":"never counted"}
`)
	if err != nil {
		t.Fatal(err)
	}
	model, prompts, broken := worldModel(t)
	send := func(text string, expected ...string) Chat {
		t.Helper()
		// Reopen the library between calls to check on-disk branch state.
		fresh := Library{dir: lib.dir}
		out, err := fresh.Generate(t.Context(), card.ID, chat.ID, text, model, Channel{}, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		prompt := <-prompts
		for _, word := range expected {
			if strings.Contains(prompt, strings.TrimPrefix(word, "!")) == strings.HasPrefix(word, "!") {
				t.Fatalf("%q did not satisfy %q", prompt, word)
			}
		}
		return out
	}
	first := send("harbor", "LIGHT", "DETAIL", "!RETRY", "!WAIT", "!EVEN", "TWICE")
	reply := first.Branches[1].Node
	export := func() []byte {
		t.Helper()
		data, err := lib.Export(card.ID, chat.ID)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := export()
	if !bytes.Contains(before, []byte(`"start":1`)) || !bytes.Contains(before, []byte(`"custom":"keep"`)) {
		t.Fatal("missing terminal metadata")
	}
	broken.Store(true)
	if _, err = lib.Generate(t.Context(), card.ID, chat.ID, "failure", model, Channel{}, func(string) {}); err == nil {
		t.Fatal("failed response committed")
	}
	<-prompts
	broken.Store(false)
	if !bytes.Equal(before, export()) {
		t.Fatal("failed turn advanced timers")
	}
	if _, err = lib.Regenerate(t.Context(), card.ID, chat.ID, reply, model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if prompt := <-prompts; strings.Contains(prompt, "LIGHT") || !strings.Contains(prompt, "RETRY") {
		t.Error("regeneration leaked state", prompt)
	}
	send("elsewhere", "!LIGHT", "!RETRY", "WAIT", "!EVEN", "TWICE")
	if _, err = lib.Change(card.ID, chat.ID, reply, "select", ""); err != nil {
		t.Fatal(err)
	}
	send("elsewhere", "LIGHT", "WAIT", "TWICE", "!EVEN")
	send("harbor", "!LIGHT", "WAIT", "!TWICE", "EVEN")
	if !bytes.Contains(export(), []byte(`"protected":true`)) {
		t.Fatal("sticky expiry did not restart cooldown")
	}
	send("harbor", "!LIGHT", "!EVEN")
	send("harbor", "LIGHT", "EVEN")
	clone, err := lib.New(card.ID, "", string(before))
	if err != nil {
		t.Fatal(err)
	}
	chat = clone
	send("elsewhere", "LIGHT", "TWICE")
}

func TestWorldLegacyStateAndRecursion(t *testing.T) {
	source := legacyV5(t)
	// Entry 0 matches the original ST source oracle hash for this exact name
	// and field order. Only the saved timer can activate the first hop.
	fixtureFile(t, filepath.Join(source, "lorebooks", "world.json"), []byte(`{
		"format":"dshgo-lorebook","version":1,"stWorldName":"原书😀","book":{"entries":{
			"0":{"uid":0,"key":["key"],"content":"entry","order":100,"position":0,"constant":false,"sticky":3,"cooldown":4},
			"1":{"uid":1,"key":["entry"],"content":"CHAIN","group":"winner","groupOverride":true},
			"2":{"uid":2,"key":["entry"],"content":"REJECTED","group":"winner"}
		}}}`))
	fixtureSQL(t, source, `
	 UPDATE chats SET settings='{"worldInfo":{"world_info_recursive":true},"lorebooks":{"chat":["world"]}}';
	 INSERT INTO node_states(node_id,full_json) VALUES ('root','{"timedWorldInfo":{"sticky":{"原书😀.0":{"hash":7691085559332039,"start":2,"end":5,"protected":false}}},"other":"ignore"}');
	 INSERT INTO node_states(node_id,delta_json) VALUES
	 ('a','[{"op":"remove","path":"/timedWorldInfo"}]'),
	 ('b','[{"op":"add","path":"/decoratorState","value":{"x":{"matches":1}}}]');
	`)
	lib := Library{dir: t.TempDir()}
	preview, err := lib.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err = lib.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	card, id := legacyID("card", "card"), legacyID("chat", "story")
	chat, err := lib.Open(card, id)
	if err != nil {
		t.Fatal(err)
	}
	model, prompts, _ := worldModel(t)
	run := func(active bool) {
		t.Helper()
		if _, err := lib.Generate(t.Context(), card, id, "go", model, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		prompt := <-prompts
		if strings.Contains(prompt, "CHAIN") != active || strings.Contains(prompt, "entry") != active || strings.Contains(prompt, "REJECTED") {
			t.Fatal(prompt)
		}
	}
	run(true)
	if _, err = lib.Change(card, id, chat.Branches[1].Choices[0].Node, "select", ""); err != nil {
		t.Fatal(err)
	}
	run(false)
}

func TestWorldCancelledScan(t *testing.T) {
	book, err := parseBook([]byte(`{"entries":{"0":{"key":["abc"],"content":"data","sticky":2}}}`))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	in := worldInput{Settings: defaultWorldSettings(), Messages: []worldMessage{{"abc", "User"}}, tokens: estimateWorldTokens,
		expand: func(s string) string { cancel(); return s }}
	if _, err = in.evaluate(ctx, []worldBook{book}); err != context.Canceled {
		t.Fatal(err)
	}
}
