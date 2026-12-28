package tavern

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func installStatePack(t *testing.T, l *Library, packID string) PackVersion {
	t.Helper()
	const schema = `{"type":"object","properties":{"cargo":{"type":"integer","default":1},"route":{"type":"string","default":"hidden-route","x-dsh-hidden":true}}}`
	manifest := fmt.Sprintf(`{"formatVersion":1,"packId":%q,"packVersion":"1","schemaPatches":[{"path":"","node":%s}],
	"dshgo":{"state":{"schema":%s,"summary":"cargo {{state:/cargo}}","rules":[
	{"id":"dock","once":true,"when":true,"do":[{"type":"state","ops":[{"op":"add","path":"/cargo","value":2,"why":"load"}]},{"type":"prompt","text":"next cargo turn"}]}]}}}`, packID, schema, schema)
	got, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, manifest}))
	if err != nil {
		t.Fatal(err)
	}
	return got.Version
}

func TestPackStateGreetingAndReply(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(`{"name":"Ada","first_mes":"Welcome","alternate_greetings":["Hello"]}`))
	if err != nil {
		t.Fatal(err)
	}
	scope := PackTarget{Kind: "character", CardID: card.ID}
	binding := addBound(t, l, scope, installStatePack(t, l, "harbor"))
	chat, err := l.New(card.ID, "Sailor", "")
	if err != nil {
		t.Fatal(err)
	}
	id := chat.ID
	check := func(cargo int) StateSnapshot {
		t.Helper()
		v := stateRead(t, l, card.ID, id)
		values, _ := v.Values.(storyObject)
		if v.Legacy || !v.Initialized || !stateEqual(values["cargo"], cargo) {
			t.Fatal("wrong state", cargo, v.Legacy, v.Initialized, v.Issues)
		}
		return v
	}
	send := func(finish string, cargo int, pending bool) {
		t.Helper()
		model := directorMain(t, func(w http.ResponseWriter, rows []Message) {
			body := string(encoded(rows))
			if strings.Contains(body, "hidden-route") || strings.Contains(body, binding) || !strings.Contains(body, fmt.Sprintf("cargo %d", cargo)) || strings.Contains(body, "next cargo turn") != pending {
				t.Error("inconsistent model state")
			}
			fmt.Fprintf(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":%q}]}`, finish)
		})
		if _, err := l.Generate(t.Context(), card.ID, id, "next", model, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	first := check(1)
	if !first.CanAutomate || !first.AutomaticEnabled || len(first.Effects) != 0 {
		t.Fatal("greeting consumed a rule")
	}
	send("length", 1, false)
	check(1)
	send("stop", 1, false)
	v := check(3)
	if bytes.Contains(encoded(v), []byte("next cargo turn")) || bytes.Contains(encoded(v), []byte(binding)) {
		t.Fatal("private prompt or binding reached panel")
	}
	send("stop", 3, true)
	send("stop", 3, false)
	v = check(3)
	editBound(t, l, scope, PackEdit{Kind: "resetOnce", BindingID: binding})
	if _, err := l.SetStateValue(card.ID, id, v.Revision, "/cargo", "7"); !errors.Is(err, errStateStale) {
		t.Fatal("accepted stale state editor", err)
	}
	send("stop", 3, false)
	check(5)
	out, err := l.Export(card.ID, id)
	if err != nil || bytes.Contains(out, []byte("schemaPatches")) || bytes.Contains(out, []byte("PackStates")) {
		t.Fatal("published definitions", err)
	}
	copy, err := l.New(card.ID, "", string(out))
	if err != nil || stateRead(t, l, card.ID, copy.ID).Writable {
		t.Fatal("portable state was authorized", err)
	}
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	if v := check(5); v.Writable || v.CanAutomate {
		t.Fatal("missing live definition allowed edits")
	}
}

func TestPackStateExistingChatDoesNotBackfill(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	addBound(t, l, PackTarget{Kind: "chat", CardID: card, ChatID: id}, installStatePack(t, l, "existing"))
	if _, err := l.Generate(t.Context(), card, id, "next", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	state, _ := storyBranch(t, l, card, id)
	if state[packConfigKey] != nil || state["dshgoStateRuntime"] != nil || state["messageVariables"] != nil {
		t.Fatal("filled an existing turn from defaults")
	}
}

func TestPackStateManualAndVersion(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	c, err := l.Import([]byte(`{"name":"Ada","first_mes":"Welcome"}`))
	if err != nil {
		t.Fatal(err)
	}
	scope := PackTarget{Kind: "global"}
	binding := addBound(t, l, scope, installStatePack(t, l, "port"))
	chat, err := l.New(c.ID, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	v := stateRead(t, l, c.ID, chat.ID)
	if info, err := l.Director(c.ID, chat.ID); err != nil || info.Story != nil {
		t.Error("valid state reference reported as a missing story", err)
	}
	v, err = l.SetStateEnabled(c.ID, chat.ID, v.Revision, false)
	if err != nil || v.AutomaticEnabled {
		t.Fatal(err)
	}
	edit, err := l.SetStateValue(c.ID, chat.ID, v.Revision, "/cargo", "5")
	if err != nil || !edit.Applied || !stateEqual(edit.Snapshot.Values.(storyObject)["cargo"], 7) {
		t.Fatal("manual rule did not settle", err)
	}
	if bytes.Contains(encoded(edit), []byte(binding)) || bytes.Contains(encoded(edit), []byte("next cargo turn")) {
		t.Fatal("leaked rule metadata")
	}
	if _, err = l.Generate(t.Context(), c.ID, chat.ID, "hello", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	v = stateRead(t, l, c.ID, chat.ID)
	if v.AutomaticEnabled || !stateEqual(v.Values.(storyObject)["cargo"], 7) {
		t.Fatal("automation ignored")
	}
	const incompatible = `{"formatVersion":1,"packId":"port","packVersion":"2","schemaPatches":[{"path":"","node":{"type":"object","properties":{"cargo":{"type":"string"}}}}]}`
	if _, err = l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, incompatible})); err != nil {
		t.Fatal(err)
	}
	editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "2"})
	current := stateRead(t, l, c.ID, chat.ID)
	if current.Writable || current.CanAutomate || !stateEqual(current.Values.(storyObject)["cargo"], 7) {
		t.Fatal("incompatible definition replaced history")
	}
	if _, err = l.SetStateEnabled(c.ID, chat.ID, v.Revision, true); !errors.Is(err, errStateProtected) {
		t.Fatal("old toggle survived version switch", err)
	}
}

func TestPackStateMixedNeverAdvancesHost(t *testing.T) {
	l, card, id := directorLibrary(t, `{"name":"Guide","first_mes":"Ready","extensions":{"dshgo":{"story":{"acts":[{"id":"dock"}]}}}}`, "")
	addBound(t, l, PackTarget{Kind: "character", CardID: card}, installStatePack(t, l, "mixed"))
	if _, err := l.SetDirector(card, id, true, 1000); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Generate(t.Context(), card, id, "now", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	state, _ := storyBranch(t, l, card, id)
	if state[storyKey] != nil || state[packConfigKey] != nil {
		t.Fatal("mixed definitions ran the host story in isolation")
	}
}

func TestPackStateEmptyFirstTurn(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	t.Cleanup(l.Close)
	card, err := l.Import([]byte(`{"name":"Ada"}`))
	if err != nil {
		t.Fatal(err)
	}
	addBound(t, l, PackTarget{Kind: "character", CardID: card.ID}, installStatePack(t, l, "sail"))
	chat, err := l.New(card.ID, "Guest", "")
	if err != nil {
		t.Fatal(err)
	}
	if state := stateRead(t, l, card.ID, chat.ID); state.Writable || state.Initialized {
		t.Fatal("empty chat wrote defaults")
	}
	if _, err = l.Generate(t.Context(), card.ID, chat.ID, "start", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	v := stateRead(t, l, card.ID, chat.ID)
	if !v.Initialized || !v.Writable || !stateEqual(v.Values.(storyObject)["cargo"], 3) {
		t.Fatal("first full turn failed to initialize state")
	}
}
