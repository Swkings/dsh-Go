package tavern

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func addBound(t *testing.T, l *Library, target PackTarget, v PackVersion) string {
	t.Helper()
	view := editBound(t, l, target, PackEdit{Kind: "create", ClientKey: "choose", PackRef: &v.Ref})
	return view.Bindings[len(view.Bindings)-1].BindingID
}

func TestPackTurnPhases(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	card, err := l.Import([]byte(`{"spec":"chara_card_v3","data":{"name":"Ada","first_mes":"next","extensions":{"regex_scripts":[{"findRegex":"GLOBAL","replaceString":"CARD","placement":[1]}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	first := boundFixture(t, l, "global", "LIGHTHOUSE", `{"findRegex":"question","replaceString":"GLOBAL","placement":[1]}`)
	addBound(t, l, PackTarget{Kind: "global"}, first)
	second := boundFixture(t, l, "actor", "MARINER", `{"findRegex":"CARD|next","replaceString":"ACTOR","placement":[1,2]}`)
	addBound(t, l, PackTarget{Kind: "character", CardID: card.ID}, second)
	chat, err := l.New(card.ID, "User", "")
	if err != nil || len(chat.Messages) != 1 || chat.Messages[0].Content != "ACTOR" {
		t.Fatal("new greeting", err)
	}
	target := PackTarget{Kind: "chat", CardID: card.ID, ChatID: chat.ID}
	display := boundFixture(t, l, "chat", "ANCHOR", `{"findRegex":"ACTOR","replaceString":"DISPLAY","placement":[2],"markdownOnly":true}`)
	id := addBound(t, l, target, display)
	send := boundFixture(t, l, "send", "SHIPYARD", `{"findRegex":"ACTOR","replaceString":"SENT","placement":[1],"promptOnly":true}`)
	addBound(t, l, target, send)
	model, requests := promptModel(t)
	reply := func() (Chat, []Message) {
		t.Helper()
		fresh := &Library{dir: l.dir}
		out, err := fresh.Generate(t.Context(), card.ID, chat.ID, "question", model, Channel{}, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		return out, <-requests
	}
	out, req := reply()
	for _, key := range []string{"LIGHTHOUSE", "MARINER", "ANCHOR", "SHIPYARD"} {
		if !strings.Contains(req[0].Content, key) {
			t.Fatal(key, req)
		}
	}
	if req[len(req)-1].Content != "SENT" || out.Messages[1].Content != "ACTOR" || out.Messages[2].Content != "ACTOR" ||
		out.Branches[2].Display == nil || *out.Branches[2].Display != "DISPLAY" {
		t.Fatal(req, out.Messages)
	}
	raw, err := l.Export(card.ID, chat.ID)
	if err != nil || bytes.Contains(raw, []byte("DISPLAY")) || bytes.Contains(raw, []byte("SENT")) {
		t.Fatal("projection persisted", err)
	}
	off := false
	editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: id, Enabled: &off})
	reopened, err := l.Open(card.ID, chat.ID)
	if err != nil || reopened.Branches[2].Display != nil {
		t.Fatal("disabled rule rendered", err)
	}
	if _, err = l.RemovePack(first.Ref, first.Availability, "remove"); err != nil {
		t.Fatal(err)
	}
	out, req = reply()
	if strings.Contains(req[0].Content, "LIGHTHOUSE") || strings.Contains(req[0].Content, "ANCHOR") ||
		!strings.Contains(req[0].Content, "SHIPYARD") || req[len(req)-1].Content != "question" || out.Branches[4].Display != nil {
		t.Fatal(req, out.Messages)
	}
}

func TestPackTurnGroup(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	for i, actor := range []string{host, chat.Group.Members[0].CharacterID, chat.Group.Members[1].CharacterID, chat.Group.Members[2].CharacterID} {
		name := []string{"HOST", "ALPHA", "BETA", "MUTED"}[i]
		v := boundFixture(t, l, name, "LORE_"+name, `{"findRegex":"next","replaceString":"`+name+`","placement":[2]}`)
		addBound(t, l, PackTarget{Kind: "character", CardID: actor}, v)
	}
	model, requests := promptModel(t)
	for i, want := range []string{"ALPHA", "BETA"} {
		speaker := chat.Group.Members[i].CharacterID
		out, err := l.GroupSend(t.Context(), host, chat.ID, "Q", speaker, model, Channel{}, func(GroupProgress) {})
		if err != nil {
			t.Fatal(err)
		}
		req := <-requests
		system := req[0].Content
		if strings.Contains(system, "LORE_HOST") || !strings.Contains(system, "LORE_MUTED") ||
			!strings.Contains(system, "LORE_ALPHA") || !strings.Contains(system, "LORE_BETA") ||
			out.Messages[len(out.Messages)-1].Content != want {
			t.Fatal(req, out.Messages)
		}
	}
}

func TestPackTurnConflict(t *testing.T) {
	l := &Library{dir: t.TempDir()}
	card, err := l.Import([]byte(`{"name":"Host"}`))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := l.New(card.ID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	v := boundFixture(t, l, "claim", "{{setglobalvar::claim::changed}}", `{"findRegex":"next","replaceString":"answer","placement":[2]}`)
	global := PackTarget{Kind: "global"}
	addBound(t, l, global, v)
	initial, err := l.Export(card.ID, chat.ID)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := l.RemovePack(v.Ref, v.Availability, "remove"); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"next"}}]}`)
	}))
	defer server.Close()
	if _, err = l.Generate(t.Context(), card.ID, chat.ID, "Q", Channel{Endpoint: server.URL, Model: "local"}, Channel{}, func(string) {}); err != errPackRevision {
		t.Fatal("accepted reply from a withdrawn binding", err)
	}
	raw, err := l.Export(card.ID, chat.ID)
	if err != nil || !bytes.Equal(initial, raw) {
		t.Fatal("conflicting reply wrote the chat", err)
	}
	if vars, err := l.globalVars(); err != nil || len(vars) != 0 {
		t.Fatal("conflicting reply wrote globals", err)
	}
}

func TestPackTurnGroupChangedBeforeSpeaker(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	speaker := chat.Group.Members[0].CharacterID
	target := PackTarget{Kind: "chat", CardID: host, ChatID: chat.ID}
	v := boundFixture(t, l, "hidden", "WITHDRAWN", `{"findRegex":"next","replaceString":"stop","placement":[2]}`)
	id := addBound(t, l, target, v)
	model, requests := promptModel(t)
	_, err := l.GroupSend(t.Context(), host, chat.ID, "saved", speaker, model, Channel{}, func(p GroupProgress) {
		if p.Delta == "" && p.Completed == 0 {
			editBound(t, l, target, PackEdit{Kind: "remove", BindingID: id})
		}
	})
	if err != errPackRevision || len(requests) != 0 {
		t.Fatal("outdated group request", err)
	}
	stored, err := l.Open(host, chat.ID)
	if err != nil || len(stored.Messages) != 1 || stored.Messages[0].Content != "saved" {
		t.Fatal("lost prior user input", err)
	}
}

func TestPackTurnActorRegexAdmission(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	speaker := chat.Group.Members[0].CharacterID
	muted := chat.Group.Members[2].CharacterID
	v := boundFixture(t, l, "harbor", "PIER", `{"findRegex":"next","replaceString":"muted","placement":[2]}`)
	target := PackTarget{Kind: "character", CardID: muted}
	id := addBound(t, l, target, v)
	s := testPackStore(t, l.dir)
	if _, err := s.db.Exec(`UPDATE gameplay_pack_versions SET inspection_json='{"resources":[]}' WHERE installed_pack_id=?`, v.Ref.InstalledPackID); err != nil {
		t.Fatal(err)
	}
	s.db.Close()
	model, requests := promptModel(t)
	out, err := l.GroupSend(t.Context(), host, chat.ID, "Q", speaker, model, Channel{}, func(GroupProgress) {})
	if err != nil || !strings.Contains((<-requests)[0].Content, "PIER") || out.Messages[len(out.Messages)-1].Content != "next" {
		t.Fatal("unrelated regex interfered with speaker or book", err)
	}
	if _, err := l.New(muted, "", ""); err != errPackInvalid {
		t.Fatal("missing diagnostic allowed actor regex", err)
	}
	view, err := l.Bindings(target)
	if err != nil || len(view.Bindings) != 1 || view.Bindings[0].Regexes != 0 || len(view.Bindings[0].Issues) != 1 {
		t.Fatal("could not inspect affected binding", err)
	}
	off := false
	editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: id, Enabled: &off})
	if _, err := l.New(muted, "", ""); err != nil {
		t.Fatal("could not disable binding", err)
	}
}
