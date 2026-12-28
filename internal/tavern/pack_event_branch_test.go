package tavern

import (
	"bytes"
	"slices"
	"testing"
)

func TestPackEventLedgerIsolation(t *testing.T) {
	packs := stateConfigPacks("a", "b")
	sources := []packDefinitionSource{eventPackSource(t, "a"), eventPackSource(t, "b")}
	for _, tc := range []struct{ name, row, code string }{
		{"future epoch", `{"installedPackId":"installed","onceEpoch":2}`, "pack_runtime_identity"},
		{"noninteger", `{"installedPackId":"installed","onceEpoch":1.0}`, "pack_runtime_identity"},
		{"detached", `{"installedPackId":"other","onceEpoch":1}`, "pack_runtime_identity"},
		{"reset", `{"installedPackId":"installed","onceEpoch":0,"events":null}`, ""},
		{"valid", `{"installedPackId":"installed","onceEpoch":1,"events":{"once":["private-first"],"consumed":[{"eventId":"x","handlerId":"private-first"}]}}`, ""},
		{"other domains", `{"installedPackId":"installed","onceEpoch":1,"worldInfo":false,"rules":false}`, ""},
		{"null", `{"installedPackId":"installed","onceEpoch":1,"events":null}`, "pack_runtime_events"},
		{"duplicate", `{"installedPackId":"installed","onceEpoch":1,"events":{"once":["x","x"]}}`, "pack_runtime_events"},
		{"bad pair", `{"installedPackId":"installed","onceEpoch":1,"events":{"consumed":[{}]}}`, "pack_runtime_events"},
		{"bad prompt", `{"installedPackId":"installed","onceEpoch":1,"events":{"pendingPrompts":[{"text":"private"}]}}`, "pack_runtime_events"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := composePackEvents(nil, packs, sources)
			doc := tree{{Row: fields{}}}
			leaf := doc.append(0, messageRow("A", "one", false))
			state := fields{packRuntimeKey: []byte(`{"v":1,"bindings":{"a":` + tc.row + `}}`)}
			if err := doc[leaf].putMacroState(state); err != nil {
				t.Fatal(err)
			}
			before := encoded(doc)
			c.checkBranch(doc, leaf, false)
			if tc.code == "" {
				if len(c.handlers) != 4 || len(c.issues) != 0 {
					t.Fatal("valid ledger blocked", c.issues)
				}
			} else if !slices.Equal(c.issues, []string{tc.code}) || len(c.handlers) != 2 || c.handlers[0].source.bindingID != "b" {
				t.Fatal("bad ledger crossed bindings", c.issues)
			}
			if !bytes.Equal(before, encoded(doc)) {
				t.Fatal("review modified ledger")
			}
		})
	}
}

func TestPackEventChatPreview(t *testing.T) {
	l, host, id := directorLibrary(t, directorCardJSON, "")
	v := turnStoryPack(t, l, "local", "1", localPackEvents)
	draft := PackEdit{Kind: "create", PackRef: &v.Ref, ClientKey: "draft"}
	check := func(chat string, code string, edits ...PackEdit) {
		t.Helper()
		target := PackTarget{Kind: "chat", CardID: host, ChatID: chat}
		view, err := l.Bindings(target)
		if err != nil {
			t.Fatal(err)
		}
		preview, err := l.PreviewBindings(target, view.Token, edits)
		if err != nil || preview.Composition == nil || preview.Composition.Events == nil {
			t.Fatal("missing chat review", err)
		}
		got := preview.Composition.Events
		if code == "" {
			if got.Handlers != 2 || len(got.Issues) > 0 {
				t.Fatal(got)
			}
		} else if got.Handlers != 0 || !slices.Equal(got.Issues, []string{code}) {
			t.Fatal(got)
		}
		if bytes.Contains(encoded(preview), []byte("saved-private")) {
			t.Fatal("branch detail escaped preview")
		}
	}
	for _, tc := range []struct{ saved, code string }{
		{`{"messageVariables":{"x":"saved-private"}}`, ""},
		{`{"messageVariables":{"dshgo":null}}`, "gameplay_state_unavailable"},
		{`{"messageVariables":false}`, "gameplay_state_unavailable"},
		{`{"dshgoPackDefinitionConfigId":"saved-private"}`, "gameplay_state_unavailable"},
		{`{"dshgoStoryRuntime":{}}`, "gameplay_state_unavailable"},
		{`{"dshgoDirectorEventRuntime":null}`, "gameplay_state_unavailable"},
		{`{"dshgoStateRuntime":null}`, "gameplay_state_unavailable"},
		{`{"dshgoSecretRuntime":{}}`, "state-protected"},
		{`{"dshgoPackRuntime":null}`, "pack_runtime_shape"},
	} {
		history := "{}\n" + `{"mes":"one","extra":{"dshgo":{"tavernState":` + tc.saved + `}}}` + "\n" + `{"mes":"two"}`
		room, err := l.New(host, "", history)
		if err != nil {
			t.Fatal(err)
		}
		check(room.ID, tc.code, draft)
		if data, err := l.Export(host, room.ID); err != nil || string(data) != history {
			t.Fatal("preview changed JSONL", err)
		}
	}
	guard := turnStoryPack(t, l, "guard", "one", `{"director":{"secretSlots":{}}}`)
	key := addBound(t, l, PackTarget{Kind: "chat", CardID: host, ChatID: id}, guard)
	check(id, "state-protected", draft, PackEdit{Kind: "remove", BindingID: key})
}
