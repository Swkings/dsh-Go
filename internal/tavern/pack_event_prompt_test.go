package tavern

import (
	"bytes"
	"slices"
	"testing"
)

func pendingPackPrompt(t *testing.T) (*Library, string, string, string) {
	t.Helper()
	l, card, chat := directorLibrary(t, directorCardJSON, "")
	v := turnStoryPack(t, l, "bells", "1", promptPackEvents)
	binding := addBound(t, l, PackTarget{Kind: "character", CardID: card}, v)
	allowPackPrompts(t, l, card, chat)
	if _, err := l.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	planPackEvent(t, l, card, chat, 1, proposeBell)
	if got := eventStep(t, l, card, chat, "length", false); got.Events["pending"] != 0 || got.Events["consumed"] != 0 {
		t.Fatal("truncated reply settled new prompts")
	}
	got := eventStep(t, l, card, chat, "stop", false)
	if got.Events["pending"] != 1 || got.Events["consumed"] != 2 || bytes.Contains(encoded(got), []byte("next {{user}}")) {
		t.Fatal("missing pending prompt or disclosed its content")
	}
	return l, card, chat, binding
}

func TestPackEventPromptDelivery(t *testing.T) {
	l, card, chat, binding := pendingPackPrompt(t)
	path, _ := l.path(card, chat)
	doc, err := readTree(path)
	if err != nil {
		t.Fatal(err)
	}
	leaf := doc.leaf()
	if len(doc[leaf].PackPromptProof) != 1 {
		t.Fatal("missing local provenance")
	}
	if err := save(path+".director", encoded(directorRecord{})); err != nil {
		t.Fatal(err)
	}
	reopened := &Library{dir: l.dir}
	t.Cleanup(reopened.Close)
	if _, err := reopened.SetDirector(card, chat, false, 100); err != nil {
		t.Fatal(err)
	}
	if off := eventStep(t, reopened, card, chat, "stop", false); off.Events["pending"] != 1 {
		t.Fatal("disabled director consumed prompt")
	}
	if _, err := reopened.SetDirector(card, chat, true, 100); err != nil {
		t.Fatal(err)
	}
	if partial := eventStep(t, reopened, card, chat, "length", true); partial.Events["pending"] != 1 {
		t.Fatal("truncation consumed prompt")
	}
	if confirmed := eventStep(t, reopened, card, chat, "stop", true); confirmed.Events["pending"] != 0 {
		t.Fatal("missing confirmation")
	}
	eventStep(t, reopened, card, chat, "stop", false)
	history, err := reopened.Export(card, chat)
	if err != nil || !bytes.Contains(history, []byte("next {{user}}")) || !bytes.Contains(history, []byte("directorEventPackPendingConsumed")) ||
		!bytes.Contains(history, []byte(binding)) || bytes.Contains(history, []byte(doc[0].PackPromptGrant.ID)) || bytes.Contains(history, []byte(doc[leaf].PackPromptProof[0])) {
		t.Fatal("incorrect portable prompt audit or exposed local proof", err)
	}
	if _, err := reopened.Change(card, chat, leaf+1, "branch", "other course"); err != nil {
		t.Fatal(err)
	}
	if sibling, err := reopened.Director(card, chat); err != nil || sibling.Events["pending"] != 1 {
		t.Fatal("a delivery escaped its branch", err)
	}
}

func TestPackEventPromptRevocation(t *testing.T) {
	l, card, chat, binding := pendingPackPrompt(t)
	if _, err := l.SetDirectorPackPrompts(card, chat, false, ""); err != nil {
		t.Fatal(err)
	}
	if resumed := allowPackPrompts(t, l, card, chat); resumed.Events["pending"] != 0 || !resumed.Stale {
		t.Fatal("fresh consent enabled an old queue or plan")
	}
	eventStep(t, l, card, chat, "stop", false)
	planPackEvent(t, l, card, chat, 1, proposeBell)
	if next := eventStep(t, l, card, chat, "stop", false); next.Events["pending"] != 1 {
		t.Fatal("new event retroactively authorized old prompts")
	}
	editBound(t, l, PackTarget{Kind: "character", CardID: card}, PackEdit{Kind: "resetOnce", BindingID: binding})
	if next := allowPackPrompts(t, l, card, chat); next.Events["pending"] != 0 {
		t.Fatal("reset admitted earlier prompt")
	}
	eventStep(t, l, card, chat, "stop", false)
}

func TestPackEventPromptAssembly(t *testing.T) {
	l, card, chat, binding := pendingPackPrompt(t)
	run, err := l.beginModelTurn(card, chat)
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	if _, err := l.SetDirectorPackPrompts(card, chat, false, ""); err != errShelfBusy {
		t.Fatal("permission changed in flight", err)
	}
	if p, err := run.prepareState("impersonate"); err != nil || p != nil {
		t.Fatal("prompt reached impersonation", err)
	}
	p, err := run.prepareState("normal")
	if err != nil || p == nil || len(p.slots) != 1 {
		t.Fatal("missing prompt", err)
	}
	m := newMacros(macroCard{}, "player")
	m.stateTurn = p
	rows := []Message{{"assistant", "then"}, {"user", "now"}}
	m.preset = &promptPreset{Context: 3 + promptCost(rows[0]) + promptCost(rows[1]), Slots: []promptSlot{{ID: "chatHistory", Depth: -1}}}
	got, err := m.assemble(Chat{Messages: rows}, worldInput{}, worldSections{})
	if err != nil || !slices.Equal(got, rows) {
		t.Fatal("prompt displaced mandatory history", err)
	}
	doc := slices.Clone(run.t)
	child := doc.append(run.parent, fields{})
	if err := p.settle(doc, child, true); err != nil || doc[child].macroState()[packRuntimeKey] != nil {
		t.Fatal("omitted prompt marked as sent", err)
	}
	editBound(t, l, PackTarget{Kind: "character", CardID: card}, PackEdit{Kind: "remove", BindingID: binding})
	channel, requests := promptModel(t)
	if _, err := run.request(t.Context(), card, "go", "normal", channel, func(string) {}); err != errPackRevision || len(requests) != 0 {
		t.Fatal("dispatched a prompt after removal", err)
	}
}

func TestPackEventPromptProvenance(t *testing.T) {
	l, card, chat, binding := pendingPackPrompt(t)
	run, err := l.beginModelTurn(card, chat)
	if err != nil {
		t.Fatal(err)
	}
	defer run.end()
	check := func(label string) {
		t.Helper()
		if p, err := run.prepareState("normal"); err != nil || p != nil {
			t.Fatal(label, err)
		}
	}
	n := &run.t[run.parent]
	proofs := n.PackPromptProof
	n.PackPromptProof = nil
	check("portable rows became trusted without local proof")
	n.PackPromptProof = proofs
	root := storyJSON(n.macroState()[packRuntimeKey])
	raw, _ := stateLookup(root, []string{"bindings", binding, "events", "pendingPrompts"})
	prompt := packRows(raw)[0]
	prompt["text"] = "other"
	if err := n.putMacroState(fields{packRuntimeKey: encoded(root)}); err != nil {
		t.Fatal(err)
	}
	check("an altered row inherited earlier permission")
}
