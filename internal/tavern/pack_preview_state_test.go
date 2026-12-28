package tavern

import (
	"bytes"
	"reflect"
	"slices"
	"testing"
)

const previewStateCard = `{"name":"Guide","first_mes":"welcome","extensions":{"dshgo":{"state":{
	"schema":{"type":"object","properties":{"hp":{"type":"integer"},"private-key":{"type":"string"}}},
	"init":{"hp":7,"private-key":"private-value"}}}}}`

func previewStatePatch(t *testing.T, l *Library) PackEdit {
	t.Helper()
	p, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, `{
		"formatVersion":1,"packId":"patch","packVersion":"1",
		"schemaPatches":[{"path":"/hp","node":{"type":"string","default":"new"}}],
		"dshgo":{"state":{"init":{"hp":"new"}}}
	}`}))
	if err != nil {
		t.Fatal(err)
	}
	return PackEdit{Kind: "create", PackRef: &p.Version.Ref, ClientKey: "patch"}
}

func checkPreviewState(t *testing.T, l *Library, target PackTarget, edits []PackEdit, want ...string) {
	t.Helper()
	before, err := l.Bindings(target)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := l.PreviewBindings(target, before.Token, edits)
	if err != nil || preview.Composition == nil || preview.Composition.State == nil {
		t.Fatal("missing composition review", err)
	}
	if got := preview.Composition.State.Issues; !slices.Equal(got, want) {
		t.Fatalf("state review %v, want %v", got, want)
	}
	for _, row := range preview.Composition.Rows {
		if slices.Contains(row.Issues, "value_type") {
			t.Fatal("the chat value was attributed to a binding")
		}
	}
	for _, text := range []string{"/hp", "private-key", "private-value", "Value does not match"} {
		if bytes.Contains(encoded(preview), []byte(text)) {
			t.Fatal("the review included a private path, value or diagnostic message")
		}
	}
	if after, err := l.Bindings(target); err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("preview persisted the draft", err)
	}
}

func TestPackPreviewSavedState(t *testing.T) {
	l, card, id := directorLibrary(t, previewStateCard, "")
	patch := previewStatePatch(t, l)
	chat := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	before := stateRead(t, l, card, id)
	if !before.ValueExists || before.ValueJSON != `{"hp":7,"private-key":"private-value"}` {
		t.Fatal("greeting did not initialize hp")
	}
	checkPreviewState(t, l, chat, nil)
	checkPreviewState(t, l, chat, []PackEdit{patch}, "value_type")
	checkPreviewState(t, l, PackTarget{Kind: "character", CardID: card}, []PackEdit{patch})
	if after := stateRead(t, l, card, id); !reflect.DeepEqual(after, before) {
		t.Fatal("preview rewrote the saved value or branch")
	}
	for _, tc := range []struct {
		name, saved string
		want        []string
	}{
		{"missing", `{}`, []string{"value_missing"}},
		{"explicit null", `{"messageVariables":{"dshgo":null}}`, []string{"value_type"}},
		{"already compatible", `{"messageVariables":{"dshgo":{"hp":"old"}}}`, nil},
		{"unverified", `{"dshgoPackDefinitionConfigId":"old","messageVariables":{"dshgo":{"hp":7}}}`, []string{"gameplay_state_unavailable"}},
		{"protected ancestor", `{"dshgoSecretRuntime":{},"messageVariables":{"dshgo":{"hp":7}}}`, []string{"state-protected"}},
		{"malformed", `{"messageVariables":false}`, []string{"message-variables-shape", "value_missing"}},
		{"bad runtime", `{"dshgoStateRuntime":null,"messageVariables":{"dshgo":{"hp":"old"}}}`, []string{"runtime_version"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			history := "{}\n" + `{"mes":"one","extra":{"dshgo":{"tavernState":` + tc.saved + `}}}` + "\n" + `{"mes":"two"}`
			room, err := l.New(card, "", history)
			if err != nil {
				t.Fatal(err)
			}
			checkPreviewState(t, l, PackTarget{Kind: "chat", CardID: card, ChatID: room.ID}, []PackEdit{patch}, tc.want...)
			if data, err := l.Export(card, room.ID); err != nil || string(data) != history {
				t.Fatal("preview changed the imported history", err)
			}
		})
	}
}

func TestPackPreviewSkipsIneligibleState(t *testing.T) {
	l, card, id := directorLibrary(t, previewStateCard, "")
	patch := previewStatePatch(t, l)
	chat := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	unsupported := turnStoryPack(t, l, "future", "one", `{"v":2}`)
	checkPreviewState(t, l, chat, []PackEdit{patch, {Kind: "create", ClientKey: "future", PackRef: &unsupported.Ref}})
	old := turnStoryPack(t, l, "retired", "one", `{}`)
	addBound(t, l, PackTarget{Kind: "global"}, old)
	if _, err := l.RemovePack(old.Ref, old.Availability, "retire"); err != nil {
		t.Fatal(err)
	}
	checkPreviewState(t, l, chat, []PackEdit{patch})
}

func TestPackPreviewSavedStateProtection(t *testing.T) {
	l, card, id := directorLibrary(t, previewStateCard, "")
	patch := previewStatePatch(t, l)
	chat := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	guard := turnStoryPack(t, l, "guard", "one", `{"director":{"secretSlots":{}}}`)
	turnStoryPack(t, l, "guard", "two", `{}`)
	create := PackEdit{Kind: "create", PackRef: &guard.Ref, ClientKey: "protected"}
	checkPreviewState(t, l, chat, []PackEdit{patch, create}, "state-protected")
	key := addBound(t, l, chat, guard)
	disable := PackEdit{Kind: "setEnabled", BindingID: key, Enabled: new(false)}
	for _, edit := range []PackEdit{disable, {Kind: "remove", BindingID: key}, {Kind: "selectVersion", BindingID: key, PackVersion: "two"}} {
		checkPreviewState(t, l, chat, []PackEdit{patch, edit}, "state-protected")
	}
	editBound(t, l, chat, disable)
	checkPreviewState(t, l, chat, []PackEdit{patch}, "value_type")
	addBound(t, l, PackTarget{Kind: "global"}, guard)
	checkPreviewState(t, l, chat, []PackEdit{patch}, "state-protected")
}
