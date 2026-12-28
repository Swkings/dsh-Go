package tavern

import (
	"bytes"
	"reflect"
	"testing"
)

func TestPackPreviewComposition(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	host, err := l.Import([]byte(`{"spec":"chara_card_v3","spec_version":"3.0","data":{"name":"Host","extensions":{"dshgo":{
		"components":{"custom":[{"id":"private-host-panel"}]},
		"director":{"secretSlots":["private-slot"]}
	}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	v := installedCast(t, l)
	member, err := l.ImportPackMember(v.Ref, "same", v.Availability.DomainID, "private-operation")
	if err != nil {
		t.Fatal(err)
	}
	g, err := l.NewGroup(host.ID, "User", Group{Title: "Preview", Activation: "manual", MaxSpeakersPerTurn: 1,
		Members: []GroupMember{{CharacterID: member.CharacterID, ModelRole: "main", Muted: true}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	global := PackTarget{Kind: "global"}
	create := PackEdit{Kind: "create", ClientKey: "new", PackRef: &v.Ref}
	base := editBound(t, l, global, create)
	preview, err := l.PreviewBindings(global, base.Token, nil)
	if err != nil || preview.Composition != nil {
		t.Fatal("global preview invented a host", err)
	}
	muted := editBound(t, l, PackTarget{Kind: "character", CardID: member.CharacterID}, create)
	character := PackTarget{Kind: "character", CardID: host.ID}
	original := editBound(t, l, character, create)
	other, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, `{
		"formatVersion":1,"packId":"source","packVersion":"1","resources":[],
		"dshgo":{"components":{"enabled":["private-host-panel"]},"theme":{"background":"private-background"}},
		"references":[
			{"pointer":"/components/enabled/0","kind":"component","source":"card","localId":"private-host-panel"},
			{"pointer":"/theme/background","kind":"asset","source":"atlas","localId":"asset"}
		]}`}))
	if err != nil {
		t.Fatal(err)
	}
	target := PackTarget{Kind: "chat", CardID: host.ID, ChatID: g.ID}
	create.CastImports = map[string]PackCastRef{"same": {member.DomainID, member.OperationID}}
	saved := editBound(t, l, target, create)
	add := PackEdit{Kind: "create", PackRef: &other.Version.Ref, ClientKey: "new", Aliases: map[string]string{"atlas": muted.Bindings[0].BindingID}}
	proposal, err := l.PreviewBindings(target, saved.Token, []PackEdit{add})
	if err != nil || proposal.Composition == nil {
		t.Fatal("group preview", err)
	}
	rows := proposal.Composition.Rows
	if len(rows) != 5 || rows[0].BindingID != base.Bindings[0].BindingID || rows[1].BindingID != muted.Bindings[0].BindingID ||
		rows[2].BindingID != original.Bindings[0].BindingID || rows[3].Cast != 1 || rows[4].BindingID != proposal.Bindings[1].BindingID {
		t.Fatal("wrong scope order or draft replacement", len(rows))
	}
	if rows[1].Definition || !rows[1].WorldInfo || rows[1].Regex || !rows[2].Definition || rows[2].WorldInfo || !rows[2].Regex ||
		rows[4].Resolved != 2 || rows[4].References != 2 || len(rows[4].Issues) > 0 {
		t.Fatal("incorrect group roles or unresolved alias")
	}
	for _, field := range []string{"private-", member.CharacterID, "/theme/", "sourceVector", "pointer", "secretSlots"} {
		if bytes.Contains(encoded(proposal.Composition), []byte(field)) {
			t.Fatal("raw declaration leaked into composition")
		}
	}
	again, err := l.Bindings(target)
	if err != nil || !reflect.DeepEqual(again, saved) {
		t.Fatal("draft changed the catalog", err)
	}
	solo, err := l.PreviewBindings(character, original.Token, []PackEdit{add})
	if err != nil || solo.Composition == nil || len(solo.Composition.Rows) != 3 || solo.Composition.Rows[2].Resolved != 1 ||
		!reflect.DeepEqual(solo.Composition.Rows[2].Issues, []string{"unresolved_reference"}) {
		t.Fatal("out-of-context alias became visible", err)
	}
	editBound(t, l, global, PackEdit{Kind: "remove", BindingID: base.Bindings[0].BindingID})
	current, err := l.PreviewBindings(target, saved.Token, nil)
	if err != nil || current.Composition == nil || len(current.Composition.Rows) != 3 {
		t.Fatal("no-edit preview retained a removed source", err)
	}
}

func TestPackPreviewSchemaReview(t *testing.T) {
	l, host, chat := directorLibrary(t, `{"spec":"chara_card_v3","data":{"name":"Pilot","extensions":{"dshgo":{"state":{
		"schema":{"type":"object","properties":{"private-key":{"type":"string"}}}
	}}}}}`, "")
	p, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, `{
		"formatVersion":1,"packId":"patch","packVersion":"1","resources":[],
		"schemaPatches":[{"path":"/private-key","node":{"type":"integer"}},{"path":"/absent/x","node":{"type":"boolean"}}],
		"dshgo":{"state":{"rules":[{"id":"hidden-rule","when":true,"do":[{"type":"notice","text":"private-notice"}]}]}}
	}`}))
	if err != nil {
		t.Fatal(err)
	}
	room := PackTarget{Kind: "chat", CardID: host, ChatID: chat}
	before, err := l.Bindings(room)
	if err != nil {
		t.Fatal(err)
	}
	after, err := l.PreviewBindings(room, before.Token, []PackEdit{{Kind: "create", PackRef: &p.Version.Ref, ClientKey: "patch"}})
	if err != nil || after.Composition == nil {
		t.Fatal("preview", err)
	}
	view := after.Composition
	if !reflect.DeepEqual(view.State, &PackStateReview{Rules: 1, Replacements: 1, Issues: []string{"schema_parent"}}) ||
		len(view.Rows) != 1 || !reflect.DeepEqual(view.Rows[0].Issues, view.State.Issues) {
		t.Fatal("schema conflict was not attributed to the binding", view.State)
	}
	for _, s := range []string{"private-", "hidden-rule", "/absent/x", "sourcePath"} {
		if bytes.Contains(encoded(after), []byte(s)) {
			t.Fatal("state internals exposed")
		}
	}
	if current, err := l.Bindings(room); err != nil || !reflect.DeepEqual(current, before) {
		t.Fatal("preview wrote the patch", err)
	}
}
