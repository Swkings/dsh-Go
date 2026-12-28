package tavern

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"
)

func boundFixture(t *testing.T, l *Library, id, text, regex string) PackVersion {
	t.Helper()
	manifest := storyObject{
		"formatVersion": 1, "packId": id, "packVersion": "1", "name": "灯塔",
		"resources": []any{
			storyObject{"kind": "lorebook", "localId": "world", "path": "island",
				"entries": []any{storyObject{"localId": "entry", "pointer": "/entries/0"}}},
			storyObject{"kind": "regex", "localId": "rule", "path": "filter"},
		},
	}
	files := map[string][]byte{"island": encoded(storyObject{"entries": []any{
		storyObject{"constant": true, "enabled": true, "content": text},
	}}), "filter": []byte(regex)}
	raw, err := encodePack(manifest, files)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := l.ImportPack(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	return saved.Version
}

func editBound(t *testing.T, l *Library, target PackTarget, edit PackEdit) PackScopeView {
	t.Helper()
	before, err := l.Bindings(target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.SetBindings(target, before.Token, rand.Text(), []PackEdit{edit}); err != nil {
		t.Fatal(err)
	}
	after, err := l.Bindings(target)
	if err != nil {
		t.Fatal(err)
	}
	return after
}

func TestPackBindingTarget(t *testing.T) {
	l := &Library{dir: filepath.Join(t.TempDir(), "library")}
	global := PackTarget{Kind: "global"}
	empty, err := l.Bindings(global)
	if err != nil || empty.Bindings == nil || len(empty.Bindings) != 0 || empty.Token != (PackRevision{}) {
		t.Fatal(empty, err)
	}
	if _, err := os.Stat(l.dir); !os.IsNotExist(err) {
		t.Fatal("read created library")
	}
	card, err := l.Import(cardFixture(t, "v3.json"))
	if err != nil {
		t.Fatal(err)
	}
	other, err := l.Import(cardFixture(t, "v3.json"))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := l.New(card.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []PackTarget{
		{}, {Kind: "global", CardID: card.ID}, {Kind: "global", ChatID: chat.ID},
		{Kind: "character", CardID: rand.Text()}, {Kind: "character", CardID: card.ID, ChatID: chat.ID},
		{Kind: "chat", CardID: other.ID, ChatID: chat.ID}, {Kind: "chat", CardID: card.ID, ChatID: "../dir"},
	} {
		if _, err = l.Bindings(target); err != errPackScope {
			t.Fatal(target, err)
		}
		if _, err = l.PreviewBindings(target, PackRevision{}, nil); err != errPackScope {
			t.Fatal(target, err)
		}
		if _, err = l.SetBindings(target, PackRevision{}, "update", nil); err != errPackScope {
			t.Fatal(target, err)
		}
	}
	v := boundFixture(t, l, "island", "private", `{"findRegex":"private","replaceString":"shown","placement":[2]}`)
	create := PackEdit{Kind: "create", ClientKey: "key", PackRef: &v.Ref}
	targets := []PackTarget{global, {Kind: "character", CardID: card.ID}, {Kind: "chat", CardID: card.ID, ChatID: chat.ID}}
	for _, target := range targets {
		saved, err := l.Bindings(target)
		if err != nil || saved.Token.Revision != 0 || saved.Token.DomainID != v.Availability.DomainID || len(saved.Bindings) != 0 {
			t.Fatal("cross-scope leak", err)
		}
		preview, err := l.PreviewBindings(target, saved.Token, []PackEdit{create})
		if err != nil || len(preview.Bindings) != 1 || preview.Token.Revision != 1 {
			t.Fatal("preview", err)
		}
		row := preview.Bindings[0]
		if row.Books != 1 || row.Regexes != 1 || row.Name != "灯塔" || row.Unavailable || !row.Enabled || row.Issues == nil {
			t.Fatal("wrong projection", row)
		}
		if row.Aliases == nil || row.CastImports == nil || len(preview.Targets) != 0 {
			t.Fatal("missing editor fields or ephemeral alias choice")
		}
		for _, hidden := range []string{"private", "sourceMap", "stableId", "inspection", "sourceVector", "manifest"} {
			if bytes.Contains(encoded(preview), []byte(hidden)) {
				t.Fatal("exposed raw fields", hidden)
			}
		}
		next := editBound(t, l, target, create)
		if len(next.Targets) == 0 || next.Targets[0].Name != "灯塔" {
			t.Fatal("missing persisted choice")
		}
		if len(next.Bindings) != 1 || next.Token != preview.Token || next.Bindings[0].BindingID == row.BindingID {
			t.Fatal("published preview")
		}
		if _, err = l.SetBindings(target, saved.Token, rand.Text(), []PackEdit{create}); err != errPackRevision {
			t.Fatal("stale edit", err)
		}
	}
	if _, err := l.RemovePack(v.Ref, v.Availability, "withdraw"); err != nil {
		t.Fatal(err)
	}
	fresh := &Library{dir: l.dir}
	for _, target := range targets {
		view, err := fresh.Bindings(target)
		if err != nil || len(view.Bindings) != 1 || !view.Bindings[0].Unavailable || len(view.Targets) > 0 ||
			view.Bindings[0].Books != 0 || view.Bindings[0].Regexes != 0 || view.Token.Revision != 1 {
			t.Fatal("withdrawn version", err)
		}
	}
}

func TestPackBindingEditorReferences(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	v := installedCast(t, l)
	cast, err := l.ImportPackMember(v.Ref, "same", v.Availability.DomainID, "adopt")
	if err != nil {
		t.Fatal(err)
	}
	global := PackTarget{Kind: "global"}
	create := PackEdit{Kind: "create", ClientKey: "new", PackRef: &v.Ref}
	source := editBound(t, l, global, create).Bindings[0]
	target := PackTarget{Kind: "character", CardID: cast.CharacterID}
	selectable, err := l.Bindings(target)
	if err != nil || len(selectable.Targets) != 1 || selectable.Targets[0] != (PackAliasTarget{BindingID: source.BindingID, Name: "cast", Scope: PackScope{Kind: "global"}}) {
		t.Fatal("saved global binding not selectable", err)
	}
	ref := PackCastRef{cast.DomainID, cast.OperationID}
	create.Aliases = map[string]string{"atlas": source.BindingID}
	create.CastImports = map[string]PackCastRef{"same": ref}
	preview, err := l.PreviewBindings(target, selectable.Token, []PackEdit{create})
	if err != nil || len(preview.Bindings) != 1 {
		t.Fatal("editor preview", err)
	}
	after := editBound(t, l, target, create)
	for _, view := range []PackScopeView{preview, after} {
		b := view.Bindings[0]
		if b.Aliases["atlas"] != source.BindingID || b.CastImports["same"] != ref || len(b.Issues) != 0 {
			t.Fatal("lost draft or persisted link")
		}
		for _, hidden := range []string{"Manifest child", "sourceMap", "historyPending", "manifestRaw", "unselected", "sourceVector"} {
			if bytes.Contains(encoded(view), []byte(hidden)) {
				t.Fatal("exposed a private record", hidden)
			}
		}
	}
	editBound(t, l, global, PackEdit{Kind: "remove", BindingID: source.BindingID})
	saved, err := l.Bindings(target)
	if err != nil || len(saved.Targets) != 1 || saved.Targets[0].BindingID != after.Bindings[0].BindingID || saved.Bindings[0].Aliases["atlas"] != source.BindingID {
		t.Fatal("removed target still offered or alias erased without an edit", err)
	}
}
