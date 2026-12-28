package tavern

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func directorPackFixture(t *testing.T, l *Library, id, version string) PackVersion {
	t.Helper()
	manifest := `{"formatVersion":1,"packId":"` + id + `","packVersion":"` + version + `","name":"private-archive",
	"dshgo":{"director":{"prompt":"private-declaration"}},
	"resources":[{"kind":"lorebook","localId":"private-book","path":"chart",
	"entries":[{"localId":"private-entry","pointer":"/entries/dock"}]},
	{"kind":"regex","localId":"rewrite","path":"rule"}]}`
	book := `{"name":"` + id + `","entries":{"dock":{"uid":"private-uid","key":["private-key"],
	"comment":"Dock","content":"private-body-` + version + `"}}}`
	saved, err := l.ImportPack(t.Context(), packCodecZIP(t,
		packCodecFile{packRoot, manifest}, packCodecFile{"chart", book},
		packCodecFile{"rule", `{"findRegex":"notmatched","replaceString":"private-rewrite","placement":[2]}`}))
	if err != nil {
		t.Fatal(err)
	}
	return saved.Version
}

func TestPackDirectorGroupCatalog(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	defer l.Close()
	member := PackTarget{Kind: "character", CardID: chat.Group.Members[0].CharacterID}
	addBound(t, l, member, directorPackFixture(t, l, "private-member", "one"))
	global := PackTarget{Kind: "global"}
	addBound(t, l, global, directorPackFixture(t, l, "Atlas", "one"))
	addBound(t, l, PackTarget{Kind: "character", CardID: host}, directorPackFixture(t, l, "Host", "one"))
	addBound(t, l, PackTarget{Kind: "chat", CardID: host, ChatID: chat.ID}, directorPackFixture(t, l, "Chat", "one"))
	disabled := addBound(t, l, global, directorPackFixture(t, l, "private-off", "one"))
	off := false
	editBound(t, l, global, PackEdit{Kind: "setEnabled", BindingID: disabled, Enabled: &off})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire struct{ Messages []Message }
		var input directorInput
		if json.NewDecoder(r.Body).Decode(&wire) != nil || len(wire.Messages) != 2 ||
			json.Unmarshal([]byte(wire.Messages[1].Content), &input) != nil {
			t.Error("invalid director payload")
			return
		}
		raw := wire.Messages[1].Content
		if strings.Contains(raw, "private-") || strings.Contains(raw, "WI_Alpha") || strings.Contains(raw, disabled) {
			t.Error("archive, private binding data or another speaker's book leaked")
		}
		var titles []string
		for _, row := range input.Catalog {
			ref := row.Reference
			if ref.Kind != "worldInfo" || ref.BookID == "" || ref.UID == "" || row.Title != "Dock" || row.Disabled {
				t.Error("invalid remapped catalog entry")
			}
			titles = append(titles, row.BookTitle)
		}
		slices.Sort(titles)
		if !slices.Equal(titles, []string{"Atlas", "Chat", "Host"}) || input.Catalog[0].BookTitle != "Chat" {
			t.Error("unexpected director scopes or strategy")
		}
		directorSuccess(w, "group")
	}))
	defer server.Close()
	state, err := l.RunDirector(t.Context(), host, chat.ID, Channel{Endpoint: server.URL, Model: "planner"})
	if err != nil || state.Stale || state.Output == nil {
		t.Fatal("group plan missing", err)
	}
	addBound(t, l, member, directorPackFixture(t, l, "other", "one"))
	if state, err = l.Director(host, chat.ID); err != nil || state.Stale {
		t.Fatal("another member invalidated the host plan", err)
	}
}

func TestPackDirectorBindingWarnings(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	binding := addBound(t, l, PackTarget{Kind: "global"}, directorPackFixture(t, l, "Atlas", "one"))
	path, _ := l.path(card, id)
	l.mu.Lock()
	defer l.mu.Unlock()
	packs, err := l.directorPacks(path)
	if err != nil || len(packs) != 1 {
		t.Fatal("missing binding", err)
	}
	before := packs.digest()
	packs[0].Issues = []storyObject{{"bindingId": binding, "code": "cast_source_version_mismatch"}}
	if books, err := packs.books(l); err != nil || len(books) != 1 || packs.digest() != before {
		t.Fatal("cast warning disabled a director book or invalidated the plan", err)
	}
	for _, code := range []string{"version_unavailable", "version_not_found"} {
		packs[0].Issues[0]["code"] = code
		if books, err := packs.books(l); err != nil || len(books) != 0 || packs.digest() == before {
			t.Fatal("missing version remained active", code, err)
		}
	}
}

func TestPackDirectorVersionAndNotes(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	run := func(notes string, count int) DirectorReference {
		t.Helper()
		helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, input directorInput) {
			if input.Previous != notes || len(input.Catalog) != count {
				t.Error("wrong prior notes or book count")
			}
			out := DirectOutput{Beat: "use-beat", Notes: "prior-plan", Prefetch: []DirectorReference{},
				Suggestions: []DirectorSuggestion{{Text: "a"}, {Text: "b"}, {Text: "c"}}, Events: []DirectorEvent{}}
			if len(input.Catalog) == 1 {
				out.Prefetch = append(out.Prefetch, input.Catalog[0].Reference)
			}
			io.WriteString(w, directMessage(directWireCall(string(encoded(out)))))
		})
		state, err := l.RunDirector(t.Context(), card, id, helper)
		if err != nil || state.Output == nil || state.Stale || state.Failure != "" {
			t.Fatal("plan failed", err)
		}
		if count == 0 {
			return DirectorReference{}
		}
		return state.Output.Prefetch[0]
	}
	stale := func(want bool) {
		t.Helper()
		state, err := l.Director(card, id)
		if err != nil || state.Output == nil || state.Stale != want {
			t.Fatalf("expected stale=%t, error=%v", want, err)
		}
	}
	run("", 0)
	first := directorPackFixture(t, l, "chart", "one")
	second := directorPackFixture(t, l, "chart", "two")
	stale(false)
	run("prior-plan", 0)
	target := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	binding := addBound(t, l, target, first)
	stale(true)
	ref := run("", 1)
	model, requests := promptModel(t)
	send := func(want string) {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "weather", model, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		raw := string(encoded(<-requests))
		if strings.Contains(raw, "prior-plan") || strings.Contains(raw, "use-beat") != (want != "") ||
			strings.Contains(raw, "private-body-") != (want != "") || !strings.Contains(raw, want) {
			t.Fatal("wrong prefetch or beat")
		}
	}
	send("private-body-one")
	editBound(t, l, target, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: "two"})
	stale(true)
	send("")
	if next := run("", 1); next != ref {
		t.Fatal("stable reference changed across versions")
	}
	send("private-body-two")
	run("prior-plan", 1)
	off, on := false, true
	editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: binding, Enabled: &off})
	stale(true)
	editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: binding, Enabled: &on})
	stale(true)
	run("", 1)
	if _, err := l.RemovePack(second.Ref, second.Availability, "withdraw"); err != nil {
		t.Fatal(err)
	}
	stale(true)
	send("")
	run("", 0)
	if raw, err := l.Export(card, id); err != nil || bytes.Contains(raw, []byte("private-body-")) {
		t.Fatal("prefetch body persisted to the transcript", err)
	}
}

func TestPackDirectorWithdrawWhilePlanning(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	version := directorPackFixture(t, l, "chart", "one")
	addBound(t, l, PackTarget{Kind: "global"}, version)
	if _, err := l.SetDirector(card, id, true, 1); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var calls atomic.Int32
	helper := directorHelper(t, func(w http.ResponseWriter, r *http.Request, input directorInput) {
		if calls.Add(1) != 1 {
			t.Error("obsolete queued plan reached the helper")
			return
		}
		close(entered)
		select {
		case <-release:
			directorSuccess(w, "late")
		case <-r.Context().Done():
		}
	})
	job, err := l.manualDirector(ctx, card, id, helper)
	if err != nil {
		t.Fatal(err)
	}
	directorSignal(t, entered)
	model := directorMain(t, func(w http.ResponseWriter, _ []Message) {
		io.WriteString(w, `{"choices":[{"message":{"content":"reply"},"finish_reason":"stop"}]}`)
	})
	if _, err := l.Generate(t.Context(), card, id, "ask", model, helper, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.RemovePack(version.Ref, version.Availability, "withdraw"); err != nil {
		t.Fatal(err)
	}
	close(release)
	directorSignal(t, job.done)
	if !errors.Is(job.err, context.Canceled) {
		t.Fatal("obsolete response accepted", job.err)
	}
	if state := directorIdle(t, l, card, id); state.Output != nil || state.Failure != "" || calls.Load() != 1 {
		t.Fatal("published or dispatched an obsolete plan")
	}
}

func TestPackDirectorNonSpeakingHostConflict(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "manual")
	defer l.Close()
	scope := PackTarget{Kind: "character", CardID: host}
	id := addBound(t, l, scope, directorPackFixture(t, l, "chart", "one"))
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, _ directorInput) { directorSuccess(w, "host") })
	if _, err := l.RunDirector(t.Context(), host, chat.ID, helper); err != nil {
		t.Fatal(err)
	}
	model, requests := promptModel(t)
	_, err := l.GroupSend(t.Context(), host, chat.ID, "", chat.Group.Members[0].CharacterID, model, helper, func(progress GroupProgress) {
		if progress.Completed == 0 && progress.Delta == "" {
			editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: id})
		}
	})
	if err != errPackRevision || len(requests) != 0 {
		t.Fatal("group used a plan after host binding removal", err)
	}
}
