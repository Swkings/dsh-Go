package tavern

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func proposeBell(items []eventTarget) []DirectorEvent {
	return []DirectorEvent{{Name: "bell", Data: "pending-event"}, {Name: items[0].WireName, Data: "inert"}}
}

func TestPackEventReplyCommit(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	scope := PackTarget{Kind: "character", CardID: card}
	first := turnStoryPack(t, l, "bell", "1", localPackEvents)
	second := turnStoryPack(t, l, "bell", "2", strings.ReplaceAll(localPackEvents, "private-notice", "new bell"))
	binding := addBound(t, l, scope, first)
	plan := planPackEvent(t, l, card, chat, 1, proposeBell)
	check := func(panel storyObject, consumed, fired int, notices ...string) {
		t.Helper()
		if panel["pack"] != true || panel["valid"] != true || panel["consumed"] != consumed || panel["fired"] != fired ||
			!slices.Equal(panel["notices"].([]string), notices) {
			t.Fatal("unexpected pack effects", panel)
		}
		for _, secret := range []string{"pending-event", "executionSource", "private-first", "private-key", binding, "dshgo.pack.event:"} {
			if bytes.Contains(encoded(panel), []byte(secret)) {
				t.Fatal("private event data in the panel")
			}
		}
	}
	check(eventStep(t, l, card, chat, "stop", false).Events, 0, 0)
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	check(eventStep(t, l, card, chat, "length", false).Events, 0, 0)
	got := eventStep(t, l, card, chat, "stop", false)
	check(got.Events, 2, 1, "private-notice")
	if !slices.Equal(got.Events["unlocks"].([]string), []string{"private-title"}) || got.Story != nil {
		t.Fatal("missing unlock or spurious story")
	}
	path, _ := l.path(card, chat)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	leaf := doc.leaf()
	saved := doc[leaf].macroState()
	if saved[eventKey] != nil || saved[packConfigKey] == nil || !bytes.Contains(saved[packRuntimeKey], []byte(plan.ID+":event:1")) ||
		bytes.Contains(saved[packRuntimeKey], []byte(plan.ID+":event:0")) {
		t.Fatal("wrong event index or ledger")
	}
	if _, err = l.ContinueReply(t.Context(), card, chat, leaf, storyModel(t, "stop"), Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	got, err = l.Director(card, chat)
	if err != nil {
		t.Fatal(err)
	}
	check(got.Events, 2, 1, "private-notice")
	check(eventStep(t, l, card, chat, "stop", false).Events, 2, 1)
	planPackEvent(t, l, card, chat, 1, proposeBell)
	editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: second.Ref.PackVersion})
	check(eventStep(t, l, card, chat, "stop", false).Events, 2, 1)
	planPackEvent(t, l, card, chat, 1, proposeBell)
	check(eventStep(t, l, card, chat, "stop", false).Events, 3, 1)
	editBound(t, l, scope, PackEdit{Kind: "resetOnce", BindingID: binding})
	planPackEvent(t, l, card, chat, 1, proposeBell)
	check(eventStep(t, l, card, chat, "stop", false).Events, 2, 1, "new bell")
	editBound(t, l, scope, PackEdit{Kind: "remove", BindingID: binding})
	got, err = l.Director(card, chat)
	if err != nil || got.Events["executable"] != false {
		t.Fatal("retired binding was executable", err)
	}
	check(got.Events, 2, 1, "new bell")
}

func TestPackEventWorldAtomicCommit(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	manifest := fmt.Sprintf(`{"formatVersion":1,"packId":"port","packVersion":"1","dshgo":%s,
		"resources":[{"kind":"lorebook","localId":"world","path":"world.json",
			"entries":[{"localId":"port","pointer":"/entries/0"}]}]}`, localPackEvents)
	book := `{"entries":{"0":{"uid":0,"constant":true,"content":"HARBOR","sticky":5}}}`
	r, err := l.ImportPack(t.Context(), packCodecZIP(t, packCodecFile{packRoot, manifest}, packCodecFile{"world.json", book}))
	if err != nil {
		t.Fatal(err)
	}
	scope := PackTarget{Kind: "global"}
	binding := addBound(t, l, scope, r.Version)
	path, _ := l.path(card, chat)
	read := func() tree {
		t.Helper()
		doc, err := readTree(path)
		if err != nil {
			t.Fatal(err)
		}
		return doc
	}
	if _, err = l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	model := directorMain(t, func(w http.ResponseWriter, rows []Message) {
		body := string(encoded(rows))
		if !strings.Contains(body, "HARBOR") || strings.Contains(body, binding) || strings.Contains(body, "private-") || strings.Contains(body, "dshgo.pack.event:") {
			t.Error("world book missing or private event data leaked")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: "+`{"choices":[{"delta":{"content":"reply"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	})
	before := encoded(read())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err = l.Generate(ctx, card, chat, "go", model, Channel{}, func(string) { cancel() }); !errors.Is(err, context.Canceled) || !bytes.Equal(before, encoded(read())) {
		t.Fatal("canceled reply changed branch", err)
	}
	if _, err = l.Generate(t.Context(), card, chat, "go", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	doc := read()
	raw := doc[doc.leaf()].macroState()[packRuntimeKey]
	bindings, _ := stateLookup(storyJSON(raw), []string{"bindings"})
	byID, _ := bindings.(storyObject)
	entry, code := readPackWorld(byID, packWorldSource{bindingID: binding, installedPackID: r.Version.Ref.InstalledPackID, onceEpoch: 1, resourceLocalID: "world", entryLocalID: "port"})
	domain := readPackEventDomain(byID, packExecutionSource{r.Version.Ref.InstalledPackID, binding, 1})
	if code != "" || !stateEqual(entry["matches"], 1) || len(domain.consumed) != 2 || len(domain.fired) != 1 {
		t.Fatal("world timer and event commit diverged", code)
	}
	editBound(t, l, scope, PackEdit{Kind: "resetOnce", BindingID: binding})
	if _, err = l.Generate(t.Context(), card, chat, "go", model, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	after, err := l.Director(card, chat)
	if err != nil || after.Events["valid"] != true || after.Events["consumed"] != 0 ||
		after.Story != nil || !stateRead(t, l, card, chat).Writable {
		t.Fatal("a world-only reset invalidated the previous event snapshot", err, after.Events)
	}
}

func TestPackEventGroupHostOnly(t *testing.T) {
	l, host, chat := groupTurnFixture(t, "listOrder")
	defer l.Close()
	member := chat.Group.Members[1].CharacterID
	scope := PackTarget{Kind: "character", CardID: host}
	addBound(t, l, scope, turnStoryPack(t, l, "owner", "1", localPackEvents))
	addBound(t, l, PackTarget{Kind: "character", CardID: member}, turnStoryPack(t, l, "member", "1", strings.ReplaceAll(localPackEvents, "private-notice", "wrong speaker")))
	model := storyModel(t, "stop")
	send := func() {
		t.Helper()
		if _, err := l.GroupSend(t.Context(), host, chat.ID, "Q", member, model, model, func(GroupProgress) {}); err != nil {
			t.Fatal(err)
		}
	}
	send()
	if _, err := l.SetDirector(host, chat.ID, true, 100); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, host, chat.ID, 1, proposeBell)
	send()
	after := directorIdle(t, l, host, chat.ID)
	if after.Events["consumed"] != 2 || !slices.Equal(after.Events["notices"].([]string), []string{"private-notice"}) {
		t.Fatal("member's binding replaced host authority")
	}
}

func TestPackEventRejectChangedProposal(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	addBound(t, l, PackTarget{Kind: "global"}, turnStoryPack(t, l, "bell", "1", localPackEvents))
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	path, _ := l.path(card, chat)
	record, err := readDirector(path)
	if err != nil {
		t.Fatal(err)
	}
	record.Latest.Output.Events[0].Data = "changed"
	if err = save(path+".director", encoded(record)); err != nil {
		t.Fatal(err)
	}
	after := eventStep(t, l, card, chat, "stop", false)
	if after.Events["consumed"] != 0 {
		t.Fatal("modified plan supplied an execution grant")
	}
}

func TestPackEventHistoryAndCurrentRestrictions(t *testing.T) {
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	scope := PackTarget{Kind: "global"}
	binding := addBound(t, l, scope, turnStoryPack(t, l, "bells", "1", localPackEvents))
	unavailable := turnStoryPack(t, l, "bells", "2", `{"director":{"eventRules":{"v":1,"rules":[{"id":"later","name":"bell","when":true,"do":[{"type":"prompt","text":"keep private"}]}]}}}`)
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	eventStep(t, l, card, chat, "stop", false)
	editBound(t, l, scope, PackEdit{Kind: "selectVersion", BindingID: binding, PackVersion: unavailable.Ref.PackVersion})
	state, err := l.Director(card, chat)
	if err != nil || state.Events["executable"] != false || state.Events["handlers"] != 0 ||
		!state.PackPromptsAvailable || state.PackPromptsEnabled ||
		!slices.Contains(state.Events["issues"].([]string), "director_pack_prompts_disabled") ||
		!slices.Equal(state.Events["notices"].([]string), []string{"private-notice"}) {
		t.Fatal("historical success hid the current restriction", err, state.Events)
	}
}

func TestPackEventProtectedCardFeedback(t *testing.T) {
	l, card, chat := directorLibrary(t, eventCardJSON(), "")
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	planCardEvent(t, l, card, chat)
	eventStep(t, l, card, chat, "stop", false)
	addBound(t, l, PackTarget{Kind: "global"}, turnStoryPack(t, l, "protected", "1", `{"director":{"secretSlots":{}}}`))
	after, err := l.Director(card, chat)
	if err != nil || after.Events["valid"] != false || after.Events["executable"] != false ||
		after.Events["notices"] != nil || after.Events["consumed"] != nil {
		t.Fatal("protected card effects remained visible", err)
	}
}
