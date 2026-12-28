package tavern

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func turnStoryPack(t *testing.T, l *Library, name, version, extension string) PackVersion {
	t.Helper()
	manifest := fmt.Sprintf(`{"formatVersion":1,"packId":%q,"packVersion":%q,"name":"private-archive","dshgo":%s}`, name, version, extension)
	got, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, manifest}))
	if err != nil {
		t.Fatal(err)
	}
	return got.Version
}

func storyBranch(t *testing.T, l *Library, card, id string) (fields, int) {
	t.Helper()
	path, err := l.path(card, id)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	return tr.storyState(tr.leaf()), len(tr[0].PackStories)
}

func TestPackStoryTurnAndDirector(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	const ext = `{"v":1,"director":{"enabled":true},"story":{"outline":"private-outline",
		"private-annotation":1,"acts":[{"id":"dock","title":"Pier","goal":"private goal","maxTurns":2,
		"when":{"and":[{"var":"advance"},"private-condition"]}},{"id":"sea","title":"Sail"}]}}`
	addBound(t, l, PackTarget{Kind: "chat", CardID: card, ChatID: id}, turnStoryPack(t, l, "voyage", "one", ext))
	send := func(finish string) DirectorState {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "sail", storyModel(t, finish), Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		return directorIdle(t, l, card, id)
	}
	// A declaration cannot activate the director. A partial answer cannot adopt
	// a definition, even after the user has enabled automatic settlement.
	if view := send("stop"); view.Enabled || view.Story != nil {
		t.Fatal("pack opted into automatic story execution")
	}
	if _, err := l.SetDirector(card, id, true, 1000); err != nil {
		t.Fatal(err)
	}
	if view := send("length"); view.Story != nil {
		t.Fatal("truncated turn advanced the story")
	}
	before := stateRead(t, l, card, id)
	if edit, err := l.SetStateValue(card, id, before.Revision, "/advance", "true"); err != nil || !edit.Applied {
		t.Fatal("set ST variable", err)
	}
	helper := directorHelper(t, func(w http.ResponseWriter, _ *http.Request, in directorInput) {
		if in.Story["currentActId"] != "dock" || in.Story["initialized"] != false || in.Card["story"] != nil {
			t.Error("director missed the admitted pack chapter")
		}
		raw := string(encoded(in))
		if strings.Contains(raw, "private-condition") || strings.Contains(raw, "private-annotation") ||
			strings.Contains(raw, "private-outline") || strings.Contains(raw, "go-story-v1-") || strings.Contains(raw, "private-archive") {
			t.Error("story declaration or storage identity leaked into director input")
		}
		directorSuccess(w, "harbor")
	})
	if got, err := l.RunDirector(t.Context(), card, id, helper); err != nil || got.Stale || got.Story != nil {
		t.Fatal("manual planning used or published a historical definition", err)
	}
	if saved, n := storyBranch(t, l, card, id); n != 0 || saved[packConfigKey] != nil || saved[storyKey] != nil {
		t.Fatal("read, manual planning or incomplete turn persisted a story")
	}
	first := send("stop")
	if first.Story["currentActId"] != "dock" || fmt.Sprint(first.Story["actTurns"]) != "1" || first.Stale {
		t.Fatal("ST local variable acted as DSH state or retired a plan early")
	}
	saved, n := storyBranch(t, l, card, id)
	if n != 1 || saved[packConfigKey] == nil || saved[storyKey] == nil {
		t.Fatal("missing private snapshot or branch reference")
	}
	local := stateRead(t, l, card, id)
	if !local.Legacy || !local.Writable || local.Values.(storyObject)["advance"] != true {
		t.Fatal("stateless story hid local variables")
	}
	if edit, err := l.SetStateValue(card, id, local.Revision, "/advance", "false"); err != nil || !edit.Applied {
		t.Fatal("stateless story locked local variables", err)
	}
	next := send("tool_calls")
	if next.Story["currentActId"] != "sea" || !next.Stale || len(next.Story["effects"].([]any)) != 1 {
		t.Fatal("chapter transition did not retire the previous director plan")
	}
	if now, count := storyBranch(t, l, card, id); count != 1 || !bytes.Equal(now[packConfigKey], saved[packConfigKey]) {
		t.Fatal("same admission produced another definition")
	}
	raw, err := l.Export(card, id)
	if err != nil || !bytes.Contains(raw, []byte(packConfigKey)) || bytes.Contains(raw, []byte("private-outline")) ||
		bytes.Contains(raw, []byte("private-annotation")) || bytes.Contains(raw, []byte("private goal")) {
		t.Fatal("invalid exported progress", err)
	}
	copy, err := l.New(card, "", string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if view, err := l.Director(card, copy.ID); err != nil || view.Story["unresolved"] != true {
		t.Fatal("portable reference unexpectedly resolved in an unrelated tree", err)
	}
}

func TestPackStoryVersionAndBranch(t *testing.T) {
	l, card, id := directorLibrary(t, directorCardJSON, "")
	const ext = `{"story":{"acts":[{"id":"dock"}]}}`
	first := turnStoryPack(t, l, "voyage", "one", ext)
	second := turnStoryPack(t, l, "voyage", "two", ext)
	third := turnStoryPack(t, l, "voyage", "three", strings.Replace(ext, "dock", "sea", 1))
	scope := PackTarget{Kind: "global"}
	binding := addBound(t, l, scope, first)
	if _, err := l.SetDirector(card, id, true, 1000); err != nil {
		t.Fatal(err)
	}
	choose := func(v PackVersion) {
		editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: v.Ref.PackVersion})
	}
	model := storyModel(t, "stop")
	send := func() DirectorState {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "go", model, Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		return directorIdle(t, l, card, id)
	}
	initial := send()
	start, _ := storyBranch(t, l, card, id)
	choose(second)
	view := send()
	continued, count := storyBranch(t, l, card, id)
	if fmt.Sprint(view.Story["actTurns"]) != "2" || count != 2 || bytes.Equal(start[packConfigKey], continued[packConfigKey]) {
		t.Fatal("equal content did not continue progress under a new binding revision")
	}
	choose(third)
	checkPrevious := func() {
		t.Helper()
		view := send()
		current, count := storyBranch(t, l, card, id)
		if view.Story["currentActId"] != "dock" || count != 2 || !bytes.Equal(current[storyKey], continued[storyKey]) ||
			!bytes.Equal(current[packConfigKey], continued[packConfigKey]) {
			t.Fatal("new or unavailable definition reinterpreted the previous chapter")
		}
	}
	checkPrevious()
	if _, err := l.RemovePack(third.Ref, third.Availability, "withdraw"); err != nil {
		t.Fatal(err)
	}
	checkPrevious()
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	checkPrevious()
	// Regenerating the first answer starts on its real parent. No snapshot
	// from the old selected leaf or another branch may block a plain card.
	target := initial.Story["nodeId"].(int)
	if _, err := l.Regenerate(t.Context(), card, id, target, model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if current, _ := storyBranch(t, l, card, id); current[packConfigKey] != nil || current[storyKey] != nil {
		t.Fatal("regeneration inherited a sibling's progress")
	}
	if _, err := l.Change(card, id, target, "select", ""); err != nil {
		t.Fatal(err)
	}
	reopened := &Library{dir: l.dir}
	defer reopened.Close()
	if got, err := reopened.Director(card, id); err != nil || got.Story["currentActId"] != "dock" || fmt.Sprint(got.Story["actTurns"]) != "2" {
		t.Fatal("reopened branch lost the withdrawn story", err)
	}
}

func TestPackStoryGroup(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "listOrder")
	defer l.Close()
	owner := PackTarget{Kind: "character", CardID: host}
	addBound(t, l, PackTarget{Kind: "global"}, turnStoryPack(t, l, "base", "one", `{"story":{"acts":[{"id":"base"}]}}`))
	addBound(t, l, owner, turnStoryPack(t, l, "host", "one", `{"story":{"acts":[{"id":"host"}]}}`))
	speaker := PackTarget{Kind: "character", CardID: chat.Group.Members[1].CharacterID}
	addBound(t, l, speaker, turnStoryPack(t, l, "guest", "one", `{"story":{"acts":[{"id":"guest"}]}}`))
	if _, err := l.SetDirector(host, chat.ID, true, 1000); err != nil {
		t.Fatal(err)
	}
	model := storyModel(t, "stop")
	if _, err := l.GroupSend(t.Context(), host, chat.ID, "Q", "", model, model, func(GroupProgress) {}); err != nil {
		t.Fatal(err)
	}
	view := directorIdle(t, l, host, chat.ID)
	if view.Story["currentActId"] != "host" || fmt.Sprint(view.Story["actTurns"]) != "1" {
		t.Fatal("a group round must settle only the host's effective definition, once")
	}
	changed := false
	_, err := l.GroupSend(t.Context(), host, chat.ID, "Q", "", model, model, func(p GroupProgress) {
		if !changed && p.Completed == 1 {
			changed = true
			addBound(t, l, owner, turnStoryPack(t, l, "late", "one", `{"story":{"acts":[{"id":"late"}]}}`))
		}
	})
	if !errors.Is(err, errPackRevision) || !changed {
		t.Fatal("group ignored a non-speaking host change without a prior plan", err)
	}
	if after := directorIdle(t, l, host, chat.ID); fmt.Sprint(after.Story["actTurns"]) != "1" {
		t.Fatal("partial round advanced the chapter")
	}
}

func TestPackStoryFallback(t *testing.T) {
	const ext = `{"story":{"acts":[{"id":"dock"}]}}`
	l, card, id := directorLibrary(t, `{"name":"Guide","first_mes":"Hello","extensions":{"dshgo":`+ext+`}}`, "")
	scope := PackTarget{Kind: "global"}
	binding := addBound(t, l, scope, turnStoryPack(t, l, "harbor", "one", ext))
	if _, err := l.SetDirector(card, id, true, 1000); err != nil {
		t.Fatal(err)
	}
	send := func() int {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "sail", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		return directorIdle(t, l, card, id).Story["nodeId"].(int)
	}
	first := send()
	before, _ := storyBranch(t, l, card, id)
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	send()
	now, n := storyBranch(t, l, card, id)
	if n != 2 || bytes.Equal(before[packConfigKey], now[packConfigKey]) || fmt.Sprint(directorIdle(t, l, card, id).Story["actTurns"]) != "2" {
		t.Fatal("matching host story could not resume a previously bound chapter")
	}
	if _, err := l.Regenerate(t.Context(), card, id, first, storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if current, _ := storyBranch(t, l, card, id); current[packConfigKey] != nil || current[storyKey] == nil {
		t.Fatal("bare-card sibling incorrectly adopted a configuration")
	}
}

func TestPackStoryPermission(t *testing.T) {
	l, card, id := directorLibrary(t, storyCard, "")
	if _, err := l.SetDirector(card, id, true, 1000); err != nil {
		t.Fatal(err)
	}
	global := PackTarget{Kind: "global"}
	binding := addBound(t, l, global, turnStoryPack(t, l, "voyage", "one", `{"story":{"acts":[{"id":"sea"}]},"state":{}}`))
	// The unsupported combination must not silently run the overridden card.
	send := func() {
		t.Helper()
		if _, err := l.Generate(t.Context(), card, id, "sail", storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
			t.Fatal(err)
		}
		if state, n := storyBranch(t, l, card, id); n != 0 || state[storyKey] != nil || state[packConfigKey] != nil {
			t.Fatal("unauthorized story advanced")
		}
	}
	send()
	editBound(t, l, global, PackEdit{Kind: "remove", BindingID: binding})
	addBound(t, l, global, turnStoryPack(t, l, "hidden", "one", `{"story":{"acts":[{"id":"sea"}]},"director":{"secretSlots":{}}}`))
	helper := directorHelper(t, func(http.ResponseWriter, *http.Request, directorInput) {
		t.Error("protected director sent a request")
	})
	if _, err := l.RunDirector(t.Context(), card, id, helper); !errors.Is(err, errDirectorProtected) {
		t.Fatal("protected manual request was not denied", err)
	}
	send()
}
