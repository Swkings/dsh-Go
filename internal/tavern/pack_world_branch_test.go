package tavern

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPackWorldBranches(t *testing.T) {
	l, card, id := directorLibrary(t, stateTurnCard, "")
	v := boundFixture(t, l, "memory", "@@dont_activate_after_match\nPACK-MEMORY", `{"findRegex":"unused","replaceString":"","placement":[1]}`)
	binding := addBound(t, l, PackTarget{Kind: "character", CardID: card}, v)
	export := func() []byte {
		t.Helper()
		raw, err := l.Export(card, id)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	check := func(count int) {
		t.Helper()
		history, err := parseTree(export())
		if err != nil {
			t.Fatal(err)
		}
		raw := history.storyState(history.leaf())[packRuntimeKey]
		saved, _ := storyJSON(raw).(storyObject)
		rows, _ := saved["bindings"].(storyObject)
		row, code := readPackWorld(rows, packWorldSource{bindingID: binding, installedPackID: v.Ref.InstalledPackID,
			onceEpoch: 1, resourceLocalID: "world", entryLocalID: "entry"})
		if code != "" || !stateEqual(row["matches"], count) || !stateEqual(stateRead(t, l, card, id).Values, storyObject{"day": count + 1}) {
			t.Fatal("branch lost either WI or state rules", count, code)
		}
	}
	prompts := make(chan bool, 1)
	model := directorMain(t, func(w http.ResponseWriter, messages []Message) {
		text := string(encoded(messages))
		if strings.Contains(text, binding) || strings.Contains(text, packRuntimeKey) {
			t.Error("private pack runtime reached the model")
		}
		prompts <- strings.Contains(text, "PACK-MEMORY")
		io.WriteString(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":"stop"}]}`)
	})
	send := func(active bool) Chat {
		t.Helper()
		fresh := Library{dir: l.dir}
		reply, err := fresh.Generate(t.Context(), card, id, "question", model, Channel{}, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		if <-prompts != active {
			t.Fatal("wrong decorator gate")
		}
		return reply
	}
	first := send(true).Branches[2].Node
	check(1)
	before := export()
	failed, requests, broken := worldModel(t)
	broken.Store(true)
	if _, err := l.Generate(t.Context(), card, id, "failure", failed, Channel{}, func(string) {}); err == nil {
		t.Fatal("expected failed model")
	}
	<-requests
	if !bytes.Equal(before, export()) {
		t.Fatal("failed request advanced pack history")
	}
	send(true)
	check(2)
	if _, err := l.Regenerate(t.Context(), card, id, first, model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if !<-prompts {
		t.Fatal("regeneration inherited another branch's decorator history")
	}
	check(1)
	if _, err := l.Change(card, id, first, "select", ""); err != nil {
		t.Fatal(err)
	}
	check(2)
	clone, err := l.New(card, "User", string(export()))
	if err != nil {
		t.Fatal(err)
	}
	id = clone.ID
	send(false)
}

func TestPackWorldSQLiteCheckpoints(t *testing.T) {
	source := legacyV5(t)
	fixtureSQL(t, source, `
		INSERT INTO node_states(node_id,full_json) VALUES ('root','{"dshgoPackRuntime":{"v":1,"bindings":{"a":{"unknown":9007199254740993}}}}');
		INSERT INTO node_states(node_id,delta_json) VALUES
		('a','[{"op":"remove","path":"/dshgoPackRuntime"}]'),
		('b','[{"op":"replace","path":"/dshgoPackRuntime","value":null}]'),('a1','[]'),('b1','[]');`)
	l := Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	p, err := l.Preview(t.Context(), source)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Confirm(t.Context(), p.ID); err != nil {
		t.Fatal(err)
	}
	raw, err := l.Export(legacyID("card", "card"), legacyID("chat", "story"))
	if err != nil {
		t.Fatal(err)
	}
	history, err := parseTree(raw)
	if err != nil {
		t.Fatal(err)
	}
	var values []json.RawMessage
	for i := range history {
		values = append(values, history.storyState(i)[packRuntimeKey])
	}
	if len(values) != 5 || values[0] != nil || !bytes.Contains(values[1], []byte("9007199254740993")) ||
		values[2] != nil || string(values[3]) != "null" || string(values[4]) != "null" {
		t.Fatal("swipe state lost an explicit null or inherited a removed field")
	}
}

func TestPackWorldEmptyChat(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Keeper"}`,
		`{"user_name":"Player","chat_metadata":{"unknown":7,"dshgoPackRuntime":{"v":1,"bindings":{"old":{"installedPackId":"p","onceEpoch":1,"rules":["x"],"events":{"once":["y"]}}}}}}`)
	v := boundFixture(t, l, "memo", "HARBOR", `{"findRegex":"unused","replaceString":"","placement":[1]}`)
	binding := addBound(t, l, PackTarget{Kind: "global"}, v)
	if _, err := l.Impersonate(t.Context(), card, id, storyModel(t, "stop"), func(string) {}); err != nil {
		t.Fatal(err)
	}
	raw, err := l.Export(card, id)
	if err != nil {
		t.Fatal(err)
	}
	history, err := parseTree(raw)
	if err != nil || len(history) != 1 || !bytes.Contains(raw, []byte(`"unknown":7`)) {
		t.Fatal("draft published a message or removed other metadata", err)
	}
	runtime := history.storyState(0)[packRuntimeKey]
	if !bytes.Contains(runtime, []byte(binding)) || !bytes.Contains(runtime, []byte(`"lastMessageCount":0`)) ||
		bytes.Contains(runtime, []byte(`"rules"`)) || bytes.Contains(runtime, []byte(`"events"`)) {
		t.Fatal("empty-chat checkpoint contained the wrong domains")
	}
}

func TestPackWorldConflictNotice(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	c, err := l.Import([]byte(`{"name":"Visitor"}`))
	if err != nil {
		t.Fatal(err)
	}
	v := boundFixture(t, l, "story", "RESTRICTED", `{"findRegex":"unused","replaceString":"","placement":[1]}`)
	id := addBound(t, l, PackTarget{Kind: "global"}, v)
	history := `{"chat_metadata":{"dshgoPackRuntime":{"v":1,"bindings":{"` + id + `":{"installedPackId":"foreign","onceEpoch":1}}}}}`
	chat, err := l.New(c.ID, "", history)
	if err != nil {
		t.Fatal(err)
	}
	model, requests := promptModel(t)
	out, err := l.Generate(t.Context(), c.ID, chat.ID, "go", model, Channel{}, func(string) {})
	if err != nil || len(out.PackIssues) != 1 || out.PackIssues[0] != "pack_runtime_identity" {
		t.Fatal("missing conflict notice", err)
	}
	sent := encoded(<-requests)
	if bytes.Contains(sent, []byte("RESTRICTED")) || bytes.Contains(sent, []byte("pack_runtime_identity")) {
		t.Fatal("invalid pack reached model")
	}
	raw, err := l.Export(c.ID, chat.ID)
	if err != nil || bytes.Contains(raw, []byte("pack_runtime_identity")) || !bytes.Contains(raw, []byte("foreign")) {
		t.Fatal("transient warning changed original snapshot", err)
	}
}
