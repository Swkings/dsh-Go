package tavern

import (
	"bytes"
	"io"
	"net/http"
	"testing"
)

func directorEveryPack(t *testing.T, l *Library, id, extension string) PackVersion {
	t.Helper()
	manifest := `{"formatVersion":1,"packId":"` + id + `","packVersion":"1","dshgo":` + extension + `}`
	pack, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, manifest}))
	if err != nil {
		t.Fatal(err)
	}
	return pack.Version
}

func TestPackDirectorEveryScopes(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	defer l.Close()
	check := func(want int) {
		t.Helper()
		s, err := l.Director(host, chat.ID)
		if err != nil || s.Enabled || s.Every != want {
			t.Fatalf("want disabled with interval %d, got %t, %d, %v", want, s.Enabled, s.Every, err)
		}
	}
	member := PackTarget{Kind: "character", CardID: chat.Group.Members[0].CharacterID}
	addBound(t, l, member, directorEveryPack(t, l, "speaker", `{"director":{"every":8}}`))
	check(1)
	addBound(t, l, PackTarget{Kind: "global"}, directorEveryPack(t, l, "global", `{"director":{"every":4}}`))
	check(4)
	owner := PackTarget{Kind: "character", CardID: host}
	first := addBound(t, l, owner, directorEveryPack(t, l, "host", `{"director":{"every":5}}`))
	second := addBound(t, l, owner, directorEveryPack(t, l, "later", `{"director":{"every":6}}`))
	check(6)
	editBound(t, l, owner, PackEdit{Kind: "reorder", BindingIDs: []string{second, first}})
	check(5)
	room := PackTarget{Kind: "chat", CardID: host, ChatID: chat.ID}
	v := directorEveryPack(t, l, "room", `{"director":{"every":1000}}`)
	addBound(t, l, room, v)
	addBound(t, l, room, directorEveryPack(t, l, "skip", `{"v":2,"director":{"every":2}}`))
	addBound(t, l, room, directorEveryPack(t, l, "inherit", `{"director":{"enabled":true}}`))
	check(1000)
	if _, err := l.RemovePack(v.Ref, v.Availability, "withdraw"); err != nil {
		t.Fatal(err)
	}
	check(5)
	editBound(t, l, owner, PackEdit{Kind: "setEnabled", BindingID: first, Enabled: new(false)})
	check(6)
	editBound(t, l, owner, PackEdit{Kind: "remove", BindingID: second})
	check(4)
}

func TestPackDirectorEveryInvalid(t *testing.T) {
	for _, raw := range []string{
		`null`, `[]`, `{"every":null}`, `{"every":true}`, `{"every":"4"}`,
		`{"every":4.0}`, `{"every":4e0}`, `{"every":0}`, `{"every":-1}`, `{"every":1001}`,
	} {
		manifest := storyJSON([]byte(`{"dshgo":{"director":` + raw + `}}`)).(storyObject)
		sources := []packDefinitionSource{{manifest: manifest}, {manifest: storyObject{}}}
		if got := packDirectorEvery(3, sources); got != 1 {
			t.Errorf("director %s returned %d, want 1", raw, got)
		}
	}
}

func TestPackDirectorEverySuggestionOnly(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	target := PackTarget{Kind: "global"}
	binding := addBound(t, l, target, directorEveryPack(t, l, "suggest", `{
		"director":{"enabled":true,"every":1,"prompt":"private-instruction",
			"eventRules":{"v":1,"rules":[{"id":"handler","name":"private-event","when":true,"do":[]}]}},
		"tools":{"allow":["private-tool"]}}`))
	main := directorMain(t, func(w http.ResponseWriter, messages []Message) {
		if bytes.Contains(encoded(messages), []byte("private-")) {
			t.Error("pack director declaration reached main model")
		}
		io.WriteString(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":"stop"}]}`)
	})
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		if bytes.Contains(encoded(in), []byte("private-")) || len(in.EventNames) != 0 {
			t.Error("pack director declaration reached helper")
		}
		directorSuccess(w, "automatic")
	})
	send := func() DirectorState {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "ask", main, helper, func(string) {}); err != nil {
			t.Fatal(err)
		}
		return directorIdle(t, l, card, id)
	}
	if s, err := l.Director(card, id); err != nil || s.Enabled || s.Every != 1 {
		t.Fatal("missing suggestion", err)
	}
	if s := send(); s.Enabled || s.Every != 1 || s.Output != nil || s.Failure != "" {
		t.Fatal("pack activated automatic directing")
	}
	if _, err := l.SetDirector(card, id, true, 2); err != nil {
		t.Fatal(err)
	}
	if s := send(); !s.Enabled || s.Every != 2 || s.Output != nil || s.Failure != "" {
		t.Fatal("pack overrode the user interval")
	}
	if s := send(); s.Output == nil || s.Failure != "" {
		t.Fatal("missing scheduled plan")
	}
	if s, err := l.SetDirector(card, id, false, 7); err != nil || s.Every != 7 {
		t.Fatal("disabled user setting lost", err)
	}
	editBound(t, l, target, PackEdit{Kind: "remove", BindingID: binding})
	reopened := &Library{dir: l.dir}
	defer reopened.Close()
	if s, err := reopened.Director(card, id); err != nil || s.Enabled || s.Every != 7 {
		t.Fatal("binding edit replaced saved interval", err)
	}
}
