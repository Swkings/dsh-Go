package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

// A matching configuration identifies a registry, not an issued prompt. Keep
// the verified queue separate from PackPromptProof, which requires local consent.
func queueCheck(config string, runtime json.RawMessage) string {
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]any{config, runtime})))
}

func (t tree) verifiedLegacyQueue(leaf int, config string, runtime json.RawMessage) bool {
	// A new branch can still inherit its parent's complete pack runtime.
	for i := leaf; i != 0; i = t[i].Parent {
		if t[i].macroState()[packRuntimeKey] != nil {
			return t[i].LegacyPromptCheck == queueCheck(config, runtime)
		}
	}
	return false
}

func legacyQueueRows(s packStateSnapshot, bindings storyObject) []storyObject {
	var pending []storyObject
	for _, source := range s.Bindings {
		row, _ := bindings[source.BindingID].(storyObject)
		events, _ := row["events"].(storyObject)
		pending = append(pending, packRows(events["pendingPrompts"])...)
	}
	return pending
}

// The outer row has already been rekeyed. Compare each inner source against
// the original installation and the issuer on this very node before remapping.
func (m *migration) remapLegacyQueue(n node, s packStateSnapshot, raw json.RawMessage) json.RawMessage {
	root, _ := storyJSON(raw).(storyObject)
	rows, _ := root["bindings"].(storyObject)
	if len(legacyQueueRows(s, rows)) == 0 {
		return nil
	}
	cfg := s.compile("")
	if cfg.events == nil {
		return nil
	}
	x, _ := storyJSON(n.Row["extra"]).(storyObject)
	own, _ := x["dshgo"].(storyObject)
	issued, _ := own["directorEventInvocation"].(storyObject)
	invocation, _ := issued["id"].(string)
	if !storyVersionOne(issued["version"]) || invocation == "" {
		return nil
	}
	effects := packRows(own["directorEventEffects"])
	stateEffects := packRows(own["stateEffects"])
	receipts := packRows(own["directorEventReceipts"])
	handlers := map[[2]string]packEventHandler{}
	for _, h := range cfg.events.handlers {
		handlers[[2]string{h.source.bindingID, h.id}] = h
	}
	used := map[string]bool{}
	for _, b := range s.Bindings {
		row, _ := rows[b.BindingID].(storyObject)
		events, _ := row["events"].(storyObject)
		domain := readPackEventDomain(rows, cfg.active[b.BindingID])
		for _, p := range packRows(events["pendingPrompts"]) {
			id, _ := p["id"].(string)
			event, _ := p["eventId"].(string)
			handler, _ := p["handlerId"].(string)
			h, ok := handlers[[2]string{b.BindingID, handler}]
			if !ok || used[id] || !domain.consumed[[2]string{event, handler}] ||
				!h.matchesLegacyPrompt(p, invocation, m.migratedBindings[b.BindingID], receipts, effects, stateEffects) {
				return nil
			}
			used[id] = true
			p["executionSource"] = h.source.identity()
		}
	}
	// Dart removes sent entries before appending this invocation's effects.
	// Do not approve a subset of its prompt actions.
	for _, effect := range effects {
		if effect["type"] != "prompt" {
			continue
		}
		id, _ := effect["effectId"].(string)
		if !used[id] {
			return nil
		}
		delete(used, id)
	}
	if len(used) != 0 {
		return nil
	}
	return encoded(root)
}

func (h packEventHandler) matchesLegacyPrompt(p storyObject, invocation, installed string, receipts, effects, stateEffects []storyObject) bool {
	source := h.source
	source.installedPackID = installed
	run, _ := p["runId"].(string)
	event, _ := p["eventId"].(string)
	index, ok := stateNativeInt(p["actionIndex"])
	if run == "" || !ok || index < 0 || index >= int64(len(h.actions)) {
		return false
	}
	action := h.actions[index].(storyObject)
	text, _ := action["text"].(string)
	if action["type"] != "prompt" || privacy.Sensitive(text) {
		return false
	}
	// Proposal IDs retain the original output index even when a previous
	// proposal was skipped and produced no receipt.
	suffix, found := strings.CutPrefix(event, run+":event:")
	indexInPlan, err := strconv.Atoi(suffix)
	if !found || err != nil || indexInPlan < 0 || strconv.Itoa(indexInPlan) != suffix {
		return false
	}
	for _, receipt := range receipts {
		if receipt["eventId"] != event || receipt["runId"] != run ||
			receipt["name"] != h.name || receipt["invocationId"] != invocation || receipt["consumed"] != true ||
			!stateEqual(receipt["executionSource"], source.identity()) {
			continue
		}
		for _, result := range packRows(receipt["handlers"]) {
			if result["handlerId"] != h.id || result["localId"] != h.id || !stateEqual(result["sourceIndex"], h.index) ||
				result["actionAccepted"] != true || result["consumed"] != true ||
				result["consumedOnce"] != h.once || !stateEqual(result["executionSource"], source.identity()) {
				continue
			}
			for _, a := range packRows(result["actions"]) {
				if !stateEqual(a["index"], index) || a["accepted"] != true {
					continue
				}
				j, ok := stateNativeInt(a["effectIndex"])
				k, valid := stateNativeInt(a["stateEffectIndex"])
				if !ok || j < 0 || j >= int64(len(effects)) || !valid || k < 0 || k >= int64(len(stateEffects)) {
					return false
				}
				effect := storyCopy(action).(storyObject)
				h.mark(effect)
				effect["executionSource"] = source.identity()
				effect["source"], effect["eventId"], effect["runId"] = "directorEvent", event, run
				effect["handlerId"], effect["actionIndex"] = h.id, index
				if !stateEqual(a["effect"], effect) {
					return false
				}
				want := stampEventEffect(effect, invocation, int(k))
				want["executionSource"] = source.identity()
				return stateEqual(stateEffects[k], effect) && stateEqual(effects[j], effect) && stateEqual(p, want)
			}
		}
	}
	return false
}
