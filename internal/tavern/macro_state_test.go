package tavern

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVariableTurnAbort(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"name":"Guide","first_mes":"{{setglobalvar::g::old}}hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"preview\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	model := Channel{Endpoint: server.URL, Model: "local"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := lib.Generate(ctx, card.ID, chat.ID, "{{.x=1}}{{$y=1}}cancel", model, Channel{}, func(string) { cancel() }); err == nil || ctx.Err() == nil {
		t.Fatal("cancelled generation committed")
	}
	if got, err := lib.globalVars(); err != nil || len(got) != 1 || got.get("g") != "old" || len(savedLocal(t, &lib, card.ID, chat.ID)) != 0 {
		t.Fatal("cancel changed variables", err)
	}
	// A stale response may not undo a concurrent edit from another chat.
	before := macroVars{"g": "old"}
	path := filepath.Join(lib.dir, "new.tree")
	if err := lib.saveTurn(path, []byte("new"), before, macroVars{"g": "new"}); err != nil {
		t.Fatal(err)
	}
	if err := lib.saveTurn(path, []byte("stale"), before, macroVars{"g": "stale"}); err == nil {
		t.Fatal("stale commit accepted")
	}
	if err := lib.saveTurn(lib.dir, []byte("rejected"), macroVars{"g": "new"}, macroVars{"g": "invalid"}); err == nil {
		t.Fatal("write to directory accepted")
	}
	if got, err := lib.globalVars(); err != nil || got.get("g") != "new" {
		t.Fatal("failed write leaked globals", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "new" {
		t.Fatal("stale turn committed", err)
	}
}

// Read through the public JSONL exporter so tests exercise the selected
// terminal projection as well as persisted node snapshots.
func savedLocal(t *testing.T, lib *Library, card, id string) macroVars {
	t.Helper()
	raw, err := lib.Export(card, id)
	var header struct {
		Metadata struct{ Variables macroVars } `json:"chat_metadata"`
	}
	if err != nil || json.Unmarshal(bytes.SplitN(raw, []byte("\n"), 2)[0], &header) != nil {
		t.Fatal("invalid exported header", err)
	}
	return header.Metadata.Variables
}

func TestVariableChatBranches(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"name":"Guide","first_mes":"opening","system_prompt":"Q={{.n}} turn={{incvar::count}} total={{incglobalvar::seen}}" }`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "User", "")
	if err != nil {
		t.Fatal(err)
	}
	model, requests, broken := worldModel(t)
	run := func(text string, target int, expected string) Chat {
		t.Helper()
		fresh := Library{dir: lib.dir}
		var out Chat
		var err error
		if target != 0 {
			out, err = fresh.Regenerate(t.Context(), card.ID, chat.ID, target, model, Channel{}, func(string) {})
		} else {
			out, err = fresh.Generate(t.Context(), card.ID, chat.ID, text, model, Channel{}, func(string) {})
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := <-requests; got != expected {
			t.Fatalf("prompt %q, want %q", got, expected)
		}
		return out
	}
	first := run("{{incvar::n}} First", 0, "Q=1 turn=1 total=1")
	answer := first.Branches[2].Node
	tail := run("{{incvar::n}} More", 0, "Q=2 turn=2 total=2")
	if tail.Messages[3].Content != "2 More" {
		t.Fatal("lost user snapshot", tail.Messages)
	}
	before, _ := lib.Export(card.ID, chat.ID)
	broken.Store(true)
	if _, err = lib.Generate(t.Context(), card.ID, chat.ID, "{{.n=fail}}failed", model, Channel{}, func(string) {}); err == nil {
		t.Fatal("failed model accepted")
	}
	if got := <-requests; got != "Q=fail turn=3 total=3" {
		t.Fatal("failure did not exercise pending writes", got)
	}
	broken.Store(false)
	if after, _ := lib.Export(card.ID, chat.ID); !bytes.Equal(before, after) {
		t.Fatal("failed generation changed a node")
	}
	alt := run("", answer, "Q=1 turn=1 total=3")
	altID := alt.Branches[2].Node
	if got := savedLocal(t, &lib, card.ID, chat.ID); got.get("n") != "1" || got.get("count") != "1" {
		t.Fatal("regen inherited the old reply", got)
	}
	change := func(i int, op, text string) Chat {
		t.Helper()
		next, err := lib.Change(card.ID, chat.ID, i, op, text)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	edited := change(altID, "edit", "{{.n=other}}edit {{.n}}")
	if edited.Messages[2].Content != "edit other" {
		t.Fatal(edited.Messages)
	}
	change(answer, "select", "")
	if got := savedLocal(t, &lib, card.ID, chat.ID); got.get("n") != "2" || got.get("count") != "2" {
		t.Fatal("sibling lost descendants", got)
	}
	change(altID, "select", "")
	export, err := lib.Export(card.ID, chat.ID)
	if err != nil || bytes.Contains(export, []byte("seen")) {
		t.Fatal("global leaked to exported chat", err)
	}
	clone, err := lib.New(card.ID, "", string(export))
	if err != nil || savedLocal(t, &lib, card.ID, clone.ID).get("n") != "other" {
		t.Fatal("copied reply lost variables", err)
	}
	branch := change(altID, "branch", "{{.n++}} branch")
	if branch.Messages[2].Content != "2 branch" {
		t.Fatal("sibling did not resume parent", branch.Messages)
	}
	run("{{.n++}} Next", 0, "Q=3 turn=1 total=4")
}

func TestVariableGreetingAndPick(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"name":"Guide","first_mes":"{{setvar::n::0}}{{setglobalvar::g::9}}opening","alternate_greetings":["{{.n=alternate}}other"]}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := lib.New(card.ID, "", "")
	if err != nil || chat.Messages[0].Content != "opening" || savedLocal(t, &lib, card.ID, chat.ID).get("n") != "0" {
		t.Fatal("greeting variables", err)
	}
	other := chat.Branches[0].Choices[1].Node
	if _, err = lib.Change(card.ID, chat.ID, other, "select", ""); err != nil || savedLocal(t, &lib, card.ID, chat.ID).get("n") != "alternate" {
		t.Fatal("alternate state", err)
	}
	plain, err := lib.Import([]byte(`{"name":"Second","first_mes":"{{.n??none}}/{{$g}}","system_prompt":"{{pick::a::b::c::d::e::f::g::h::i::j}}"}`))
	if err != nil {
		t.Fatal(err)
	}
	fresh := Library{dir: lib.dir}
	separate, err := fresh.New(plain.ID, "", "")
	if err != nil || separate.Messages[0].Content != "none/9" {
		t.Fatal("incorrect global or local scope", separate.Messages, err)
	}
	model, requests, _ := worldModel(t)
	// tavern_engine_test.dart: the card's first_mes setter runs again
	// during eager preparation, after capturing each expanded user row.
	eager, err := fresh.Import([]byte(`{"name":"Reset","first_mes":"{{setvar::n::0}}Hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	reset, err := fresh.New(eager.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		out, err := fresh.Generate(t.Context(), eager.ID, reset.ID, "{{.n++}} question", model, Channel{}, func(string) {})
		if err != nil || out.Messages[len(out.Messages)-2].Content != "1 question" || savedLocal(t, &fresh, eager.ID, reset.ID).get("n") != "0" {
			t.Fatal("eager greeting write", out.Messages, err)
		}
		<-requests
	}
	// macro_hash_cache_test.dart: zero is a valid cached hash in modern mode.
	for _, tc := range []struct{ header, expected string }{
		{`{"main_chat":"Review"}`, "d"},
		{`{"main_chat":"Review","chat_id_hash":0}`, "a"},
		{`{"chat_id_hash":42}`, "g"},
		{`{"chat_id_hash":0.5}`, "c"},
	} {
		raw := `{"chat_metadata":` + tc.header + "}\n" + `{"mes":"G"}`
		imported, err := fresh.New(plain.ID, "", raw)
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if _, err = fresh.Generate(t.Context(), plain.ID, imported.ID, "test", model, Channel{}, func(string) {}); err != nil {
				t.Fatal(err)
			}
			if got := <-requests; got != tc.expected {
				t.Fatal(tc.header, got)
			}
			export, err := fresh.Export(plain.ID, imported.ID)
			if err != nil || !bytes.Contains(export, []byte("chat_id_hash")) {
				t.Fatal("missing pick cache", err)
			}
			imported, err = fresh.New(plain.ID, "", string(export))
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestVariableImportedFirstMessage(t *testing.T) {
	lib := Library{dir: t.TempDir()}
	card, err := lib.Import([]byte(`{"name":"Guide","system_prompt":"FIRST={{lastCharMessage}}"}`))
	if err != nil {
		t.Fatal(err)
	}
	const document = `{"chat_metadata":{"variables":{"stage":"old","literal":"{{incglobalvar::bad}}"}}}
{"mes":"GREET={{getvar::stage}}","extra":{"custom":true}}
`
	chat, err := lib.New(card.ID, "", document)
	if err != nil {
		t.Fatal(err)
	}
	model, requests, broken := worldModel(t)
	broken.Store(true)
	if _, err = lib.Generate(t.Context(), card.ID, chat.ID, "{{.stage=failed}}go", model, Channel{}, func(string) {}); err == nil {
		t.Fatal("model expected to fail")
	}
	if got := <-requests; got != "FIRST=GREET=failed" {
		t.Fatal(got)
	}
	if raw, _ := lib.Export(card.ID, chat.ID); string(raw) != document {
		t.Fatal("failed request mutated greeting")
	}
	broken.Store(false)
	out, err := lib.Generate(t.Context(), card.ID, chat.ID, "{{lastCharMessage}}{{.stage=new}}", model, Channel{}, func(string) {})
	if err != nil || out.Messages[0].Content != "GREET=new" || out.Messages[1].Content != "GREET={{getvar::stage}}" {
		t.Fatal(out.Messages, err)
	}
	if got := <-requests; got != "FIRST=GREET=new" {
		t.Fatal(got)
	}
	if raw, _ := lib.Original(card.ID, chat.ID); string(raw) != document {
		t.Fatal("original message lost")
	}
	if global, err := lib.globalVars(); err != nil || len(global) > 0 {
		t.Fatal("read executed a literal", err)
	}
}

func TestVariableExcludedFirstMessage(t *testing.T) {
	const first = "{{setvar::l::x}}{{setglobalvar::g::y}}opening"
	for _, role := range []string{"character", "system"} {
		t.Run(role, func(t *testing.T) {
			lib := Library{dir: t.TempDir()}
			card, err := lib.Import([]byte(`{"name":"Guide","system_prompt":"HAS={{hasvar::l}}/{{hasglobalvar::g}}"}`))
			if err != nil {
				t.Fatal(err)
			}
			row := messageRow("Guide", first, false)
			if role == "system" {
				row["extra"] = json.RawMessage(`{"dshgo":{"chatJsonl":{"version":1,"role":"system","hidden":false}}}`)
			}
			c, err := lib.New(card.ID, "", "{}\n"+string(encoded(row)))
			if err != nil {
				t.Fatal(err)
			}
			if role == "character" {
				if _, err = lib.SetHidden(card.ID, c.ID, 1, true); err != nil {
					t.Fatal(err)
				}
			}
			model, requests := promptModel(t)
			if _, err = lib.Generate(t.Context(), card.ID, c.ID, "go", model, Channel{}, func(string) {}); err != nil {
				t.Fatal(err)
			}
			if got := <-requests; len(got) != 2 || got[0] != (Message{"system", "HAS=false/false"}) || got[1] != (Message{"user", "go"}) {
				t.Error("excluded macros changed the request", got)
			}
			fresh := Library{dir: lib.dir}
			if vars, err := fresh.globalVars(); err != nil || len(vars) != 0 || len(savedLocal(t, &fresh, card.ID, c.ID)) != 0 {
				t.Error("excluded macros changed saved variables", err)
			}
			if nodes, err := fresh.Tree(card.ID, c.ID); err != nil || len(nodes) != 3 || nodes[0].Preview != first || nodes[0].Role != role || nodes[0].Hidden != (role == "character") {
				t.Error("excluded row changed", nodes, err)
			}
		})
	}
}

func TestVariableLegacyState(t *testing.T) {
	source := legacyV5(t)
	fixtureFile(t, filepath.Join(source, "settings.json"), []byte(`{"globalVariables":{"sensitive":"not-to-copy"}}`))
	fixtureSQL(t, source, `
	 INSERT INTO node_states(node_id,full_json) VALUES ('root','{"variables":{"n":"start"},"stChatIdHash":42,"private":"not-to-copy"}');
	 INSERT INTO node_states(node_id,delta_json) VALUES
	 ('a','[{"op":"replace","path":"/variables","value":{"n":"left"}}]'),
	 ('b','[{"op":"replace","path":"/variables","value":{"n":"right"}}]'),
	 ('a1','[]'),('b1','[]');
	 UPDATE nodes SET extra='{"dshgo":{"tavernState":{"variables":{"n":"portable"},"stChatIdHash":null}}}' WHERE id='a1';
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
	if got := savedLocal(t, &lib, card, id).get("n"); got != "right" {
		t.Fatal("delta inheritance lost", got)
	}
	raw, err := lib.Export(card, id)
	if err != nil || strings.Contains(string(raw), "not-to-copy") || !strings.Contains(string(raw), `"chat_id_hash":42`) {
		t.Fatal("wrong projected fields", err)
	}
	if _, err = os.Stat(filepath.Join(lib.dir, "variables.json")); !os.IsNotExist(err) {
		t.Fatal("globals from unversioned settings imported")
	}
	chat, err := lib.Open(card, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = lib.Change(card, id, chat.Branches[1].Choices[0].Node, "select", ""); err != nil {
		t.Fatal(err)
	}
	if got := savedLocal(t, &lib, card, id).get("n"); got != "portable" {
		t.Fatal("SQL overrode portable source", got)
	}
	fixtureFile(t, filepath.Join(source, "settings.json"), []byte(`{"version":1,"globalVariables":{"n":"shared"}}`))
	preview, err = lib.Preview(t.Context(), source)
	if err != nil || preview.Globals != 1 || preview.Skipped != 3 || preview.Cards+preview.Chats+preview.Books != 0 {
		t.Fatal("variables-only migration", preview, err)
	}
	if err = lib.Confirm(t.Context(), preview.ID); err != nil {
		t.Fatal(err)
	}
	if got := savedLocal(t, &lib, card, id).get("n"); got != "portable" {
		t.Fatal("global import overwrote selected local state")
	}
	other, err := lib.Import([]byte(`{"name":"Other","first_mes":"{{getglobalvar::n}}/{{getvar::n}}"}`))
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := lib.New(other.ID, "", "")
	if err != nil || fresh.Messages[0].Content != "shared/" {
		t.Fatal("globals not available to a new chat", err)
	}
}
