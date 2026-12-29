package tavern

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func checkSecretHistory(t *testing.T, l *Library, card, id string, declared bool) {
	t.Helper()
	status, err := l.Director(card, id)
	if err != nil || status.Enabled || status.Secrets["declared"] != declared || status.Secrets["valid"] != declared ||
		status.Secrets["history"] != true || status.Secrets["historyValid"] != true || status.Secrets["bindings"] != 1 {
		t.Fatal("wrong declaration or branch history", err)
	}
	state, err := l.State(card, id)
	if err != nil || state.Writable || state.CanAutomate || state.ValueExists || state.Values != nil || state.Schema != nil {
		t.Fatal("history made protected state available", err)
	}
	if _, err := l.SetDirector(card, id, true, 1); !errors.Is(err, errDirectorProtected) {
		t.Fatal("history authorized planning", err)
	}
	chat, err := l.Open(card, id)
	if err != nil || bytes.Contains(encoded([]any{status, state, chat}), []byte("private-")) {
		t.Fatal("panel exposed a private field", err)
	}
}

func TestSecretPanelScopes(t *testing.T) {
	ordinary := strings.Replace(secretTestCard, `,"director":`+secretTestDirector, "", 1)
	l, card, id := directorLibrary(t, ordinary, "")
	group := initialStateGroup(t, l, card, secretTestCard, false)
	check := func(chat string, present, valid bool) {
		t.Helper()
		state, err := l.Director(card, chat)
		view := state.Secrets
		if err != nil || (view != nil) != present || present && (view["declared"] != true || view["history"] != false || view["valid"] != valid) ||
			valid && view["slots"] != 1 || bytes.Contains(encoded(state), []byte("private-")) {
			t.Fatal("wrong declaration for the selected host", err)
		}
	}
	check(id, false, false)
	check(group.ID, false, false)
	actor := PackTarget{Kind: "character", CardID: group.Group.Members[0].CharacterID}
	declaration := turnStoryPack(t, l, "policy", "one", `{"director":`+secretTestDirector+`}`)
	addBound(t, l, actor, declaration)
	check(group.ID, false, false)
	target := PackTarget{Kind: "character", CardID: card}
	binding := addBound(t, l, target, declaration)
	check(id, true, true)
	check(group.ID, true, true)
	chat := PackTarget{Kind: "chat", CardID: card, ChatID: id}
	later := addBound(t, l, chat, turnStoryPack(t, l, "clear", "one", `{"director":{"secretSlots":null}}`))
	check(id, true, false)
	check(group.ID, true, true)
	if _, err := l.SetDirector(card, id, true, 1); !errors.Is(err, errDirectorProtected) {
		t.Fatal("later null lifted protection", err)
	}
	editBound(t, l, chat, PackEdit{Kind: "remove", BindingID: later})
	check(id, true, true)
	editBound(t, l, target, PackEdit{Kind: "setEnabled", BindingID: binding, Enabled: new(false)})
	check(id, false, false)
	addBound(t, l, PackTarget{Kind: "global"}, declaration)
	check(id, true, true)
}

func TestSecretPanelNeverAuthorizesRelease(t *testing.T) {
	history := "{}\n" + `{"mes":"visible","extra":{"dshgo":{"tavernState":{"messageVariables":{"dshgo":{"vault":{"private/fact":"private-value"},"entity":"private-entity","ready":true}},"dshgoSecretRuntime":` + secretTestHistory + `}}}}`
	l, card, id := directorLibrary(t, secretTestCard, history)
	checkSecretHistory(t, l, card, id, true)
	if _, err := l.SetStateValue(card, id, "", "/ready", "false"); !errors.Is(err, errStateProtected) {
		t.Fatal("protected edit accepted", err)
	}
	main, requests := promptModel(t)
	if _, err := l.Generate(t.Context(), card, id, "continue", main, Channel{}, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encoded(<-requests), []byte("private-")) {
		t.Fatal("protected information reached the main model")
	}
	checkSecretHistory(t, l, card, id, true)
}

func TestSecretPanelMalformedHistory(t *testing.T) {
	for _, raw := range []string{"null", `{"version":2,"bindings":[]}`,
		strings.Replace(secretTestHistory, "private-entity", "other", 1),
		strings.Replace(secretTestHistory, "/vault/private~1fact", "/bad~3", 1),
		strings.Replace(secretTestHistory, `"proposalIndex":0`, `"proposalIndex":0.0`, 1),
		strings.Replace(secretTestHistory, `"proposalIndex":0`, `"executionSource":{"kind":"pack"},"proposalIndex":0`, 1),
		strings.Replace(secretTestHistory, `"proposalIndex":0`, `"executionSource":{"kind":"unknown"},"proposalIndex":0`, 1),
		strings.Replace(secretTestHistory, secretTestBinding, secretTestBinding+","+secretTestBinding, 1),
	} {
		history := "{}\n" + `{"mes":"visible","extra":{"dshgo":{"tavernState":{"dshgoSecretRuntime":` + raw + `}}}}`
		l, card, id := directorLibrary(t, secretTestCard, history)
		status, err := l.Director(card, id)
		v := status.Secrets
		if err != nil || v["valid"] != true || v["history"] != true || v["historyValid"] != false ||
			v["bindings"] != 0 || string(encoded(v["issues"])) != `["secret_ledger_unavailable"]` || bytes.Contains(encoded(v), []byte("private-")) {
			t.Fatal("unverified ledger exposed or counted", err)
		}
	}
}

const secretTestBinding = `{"bindingId":"private-registration","bindingKey":"f597451e496ce31feeb3131c16e55ef722cc356c5c2bb0f74376cb2999ac7603","slotId":"private-slot","entityId":"private-entity","path":"/vault/private~1fact","definitionFingerprint":"private-config","valueHash":"private-hash","valueType":"string","sourceNodeId":"private-source","inputSourceFingerprint":"private-input","boundNodeId":"private-anchor","beforeStateFingerprint":"private-before","afterStateFingerprint":"private-after","generationInvocationId":"private-turn","bindReceiptId":"private-receipt","proposalRunId":"private-proposal","proposalIndex":0,"characterId":"private-card","policyVersion":1}`
const secretTestHistory = `{"version":1,"bindings":[` + secretTestBinding + `]}`

func TestSecretHistoryPhysicalSnapshots(t *testing.T) {
	source := legacyGroupFixture(t)
	fixtureSQL(t, source, `
        UPDATE group_chats SET initial_state='{"dshgoSecretRuntime":`+secretTestHistory+`}' WHERE chat_id='empty';
        INSERT INTO node_states(node_id,full_json) VALUES ('host','{"dshgoSecretRuntime":null}');
        INSERT INTO node_states(node_id,delta_json) VALUES
          ('user','[{"op":"replace","path":"/dshgoSecretRuntime","value":`+secretTestHistory+`}]'),
          ('left','[{"op":"remove","path":"/dshgoSecretRuntime"}]'), ('right','[]');`)
	l, card, id, doc := migrateStory(t, source, "group")
	defer l.Close()
	checkSecretHistory(t, l, card, id, false)
	checkSecretHistory(t, l, card, legacyID("chat", "empty"), false)
	if got := doc.secretHistory(1); got == nil || got.Valid {
		t.Fatal("invalid checkpoint lost its protection")
	}
	if doc.secretHistory(3) != nil || !doc.protectedBranch(3) {
		t.Fatal("removed ledger reused or branch protection lost")
	}
	raw, err := l.Export(card, id)
	if err != nil || bytes.Contains(raw, []byte("private-")) || bytes.Contains(encoded(doc), []byte("private-")) ||
		bytes.Contains(raw, []byte("SecretHistory")) || !bytes.Contains(raw, []byte("dshgoDirectorProtected")) {
		t.Fatal("physical details retained or protection lost", err)
	}
	if _, err := l.Change(card, id, 3, "select", ""); err != nil {
		t.Fatal(err)
	}
	if v, err := l.Director(card, id); err != nil || v.Secrets != nil {
		t.Fatal("sibling ledger counted", err)
	}
	if _, err := l.SetDirector(card, id, true, 1); !errors.Is(err, errDirectorProtected) {
		t.Fatal("missing ledger unprotected ancestor", err)
	}
}
