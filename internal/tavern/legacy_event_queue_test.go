package tavern

import (
	"bytes"
	"fmt"
	"testing"
)

// Make all three Dart records agree first, including the old installation.
// No portable queue or display-only receipt can supply the private check.
func legacyQueueFixture(t *testing.T, change string) tree {
	t.Helper()
	text := "next {{user}}"
	if change == "sensitive" {
		text = "password: synthetic"
	}
	manifest := nativeEventManifest(t, "v1")
	registry := manifest["dshgo"].(storyObject)["director"].(storyObject)["eventRules"].(storyObject)
	rule := packRows(registry["rules"])[0]
	rule["do"] = []any{storyObject{"type": "prompt", "text": text}}
	s := composePackStateConfig(nil, stateConfigPacks("a"), []packDefinitionSource{{"a", manifest}}, false).snapshot
	s.bindLegacyVersions([]string{"v1"})
	s.LegacyCheck = s.configID()
	id := fmt.Sprintf("%x", s.Sources)
	src := packExecutionSource{"old", "a", 1}.identity()
	effect := storyObject{"type": "prompt", "text": text, "source": "directorEvent", "executionSource": src, "localId": "private-mixed", "sourceIndex": 0, "eventId": "run:event:0", "runId": "run", "handlerId": "private-mixed", "actionIndex": 0}
	action := storyObject{"index": 0, "accepted": true, "effectIndex": 0, "stateEffectIndex": 0, "effect": storyCopy(effect)}
	handler := storyObject{"handlerId": "private-mixed", "localId": "private-mixed", "actionAccepted": true, "executionSource": src, "sourceIndex": 0, "consumed": true, "consumedOnce": true, "actions": []any{action}}
	receipt := storyObject{"runId": "run", "name": "bell", "eventId": "run:event:0", "invocationId": "issue", "consumed": true, "executionSource": src, "handlers": []any{handler}}
	prompt := stampEventEffect(effect, "issue", 0)
	prompt["executionSource"] = storyCopy(src)
	pair := storyObject{"eventId": "run:event:0", "handlerId": "private-mixed"}
	events := storyObject{"consumed": []any{pair}, "once": []any{"private-mixed"}, "pendingPrompts": []any{prompt}}
	root := storyObject{"v": 1, "bindings": storyObject{"a": storyObject{"installedPackId": "old", "onceEpoch": 1, "events": events}}}
	own := storyObject{"directorEventInvocation": storyObject{"version": 1, "id": "issue"}, "directorEventReceipts": []any{receipt},
		"directorEventEffects": []any{effect}, "stateEffects": []any{effect}, "tavernState": storyObject{
			"messageVariables": storyObject{"dshgo": storyObject{"cargo": 7, "locked": 7}}, packRuntimeKey: root, packConfigKey: id}}
	switch change {
	case "sensitive", "":
	case "text":
		prompt["text"] = "other"
	case "id":
		prompt["id"] = "other"
	case "action":
		prompt["actionIndex"] = 1
	case "receipt":
		delete(own, "directorEventReceipts")
	case "stateEffects":
		delete(own, "stateEffects")
	case "unaccepted":
		action["accepted"] = false
	case "owner":
		prompt["executionSource"].(storyObject)["installedPackId"] = "installed"
	case "other-binding":
		prompt["executionSource"].(storyObject)["bindingId"] = "b"
	case "run":
		receipt["runId"] = "other"
	case "position":
		handler["sourceIndex"] = 1
	case "pair":
		pair["eventId"] = "run:event:1"
	case "epoch":
		src["onceEpoch"] = 2
	case "missing":
		own["directorEventEffects"] = []any{effect, storyObject{"type": "prompt", "effectId": "other"}}
	case "duplicate":
		events["pendingPrompts"] = []any{prompt, prompt}
	case "payload":
		prompt["extra"] = "untrusted"
	default:
		t.Fatal(change)
	}
	doc := tree{{Row: fields{}, Next: 1, PackStates: map[string]packStateSnapshot{id: s}},
		{LegacyPackEventAudit: true, Row: fields{"extra": encoded(storyObject{"dshgo": own})}}}
	m := migration{migratedBindings: map[string]string{"a": "old"}, packIDs: map[string]string{"old": "installed"}}
	if err := m.remapPackRuntime(t.Context(), doc, nil); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestLegacyEventQueueProvenance(t *testing.T) {
	doc := legacyQueueFixture(t, "")
	if _, ok := doc.savedPackState(1); !ok || len(doc.legacyEventRows(1)) != 1 || len(doc[1].PackPromptProof) != 0 {
		t.Fatal("verified migration missing or implicitly adopted")
	}
	rows := doc.legacyEventRows(1)
	if rows[0]["executionSource"].(storyObject)["installedPackId"] != "installed" {
		t.Fatal("stale nested installation")
	}
	child := doc.append(1, messageRow("guide", "next", false))
	if _, ok := doc.savedPackState(child); !ok || len(doc.legacyEventRows(child)) != 1 {
		t.Fatal("an inherited queue lost its issuer")
	}
	doc[child].PackPromptProof = []string{"obsolete"}
	if doc.legacyEventRows(child) != nil || len(doc.legacyEventRows(1)) != 1 {
		t.Fatal("a revoked proof was reusable or escaped its branch")
	}
	raw := doc[1].macroState()[packRuntimeKey]
	if err := doc[1].putMacroState(fields{packRuntimeKey: bytes.ReplaceAll(raw, []byte("next"), []byte("other"))}); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.savedPackState(1); ok {
		t.Fatal("modified prompt inherited trust")
	}
	for _, change := range []string{"sensitive", "text", "id", "action", "receipt", "stateEffects", "unaccepted", "owner", "other-binding", "run", "position", "pair", "epoch", "missing", "duplicate", "payload"} {
		t.Run(change, func(t *testing.T) {
			altered := legacyQueueFixture(t, change)
			if _, ok := altered.savedPackState(1); ok || len(altered.legacyEventRows(1)) != 0 {
				t.Fatal("invalid queue admitted")
			}
		})
	}
}
