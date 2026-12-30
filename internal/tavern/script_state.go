package tavern

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
)

var (
	errScriptProtected = errors.New("tavern/script-protected")
	errScriptStale     = errors.New("tavern/script-stale")
)

func (t tree) scriptVariables() (map[string]any, error) {
	leaf := t.leaf()
	if t.protectedBranch(leaf) {
		return nil, errScriptProtected
	}
	state := t[leaf].macroState()
	if leaf == 0 {
		state = fields{}
		if !readObject(t[0].Row["chat_metadata"], &state) {
			return nil, errShelfStorage
		}
	}
	values := map[string]any{}
	if raw := state["variables"]; len(raw) != 0 && string(raw) != "null" {
		if json.Unmarshal(raw, &values) != nil {
			return nil, errShelfStorage
		}
	}
	return values, nil
}

// A chat with no messages keeps variables in the header until the first
// append. Once branches exist only the selected terminal owns this change.
func (t tree) setScriptVariables(before, after map[string]any) (bool, error) {
	if after == nil || reflect.DeepEqual(before, after) {
		return false, nil
	}
	values, err := json.Marshal(after)
	if err != nil {
		return false, errInvalidScript
	}
	if leaf := t.leaf(); leaf != 0 {
		if err = t[leaf].putMacroState(fields{"variables": values}); err != nil {
			return false, err
		}
	} else {
		meta := fields{}
		if !readObject(t[0].Row["chat_metadata"], &meta) {
			return false, errShelfStorage
		}
		meta["variables"] = values
		t[0].Row["chat_metadata"] = encoded(meta)
	}
	t[0].Revision++
	return true, nil
}

func (t tree) saveScriptVariables(path string) error {
	raw, err := json.Marshal(t)
	if err != nil || save(path+".tree", raw) != nil {
		return errShelfStorage
	}
	return nil
}

func (s Script) hasButton(name string) bool {
	if name == "" {
		return true
	}
	for _, b := range s.Buttons {
		if s.ButtonsEnabled && b.Visible && b.Name == name {
			return true
		}
	}
	return false
}

type scriptSelection struct {
	card, chat, digest, button string
	reply, sent                string
}

// The caller holds l.mu only for snapshot and publication. A button can
// never supply source, variables, a path or a replacement script identity.
func (l *Library) selectedScript(key scriptSelection) (Script, tree, string, error) {
	scripts, t, path, err := l.selectedScripts(key, []string{key.digest}, nil)
	if err != nil {
		return Script{}, nil, "", err
	}
	return scripts[0], t, path, nil
}

func (l *Library) selectedScripts(key scriptSelection, digests []string, owner *modelTurn) ([]Script, tree, string, error) {
	// Only the group turn that issued this private offer may dispatch
	// between speakers while the conversation is still busy.
	if owner != nil {
		if l.scriptOffer != owner.receipt || owner.id != key.chat {
			return nil, nil, "", errScriptStale
		}
	} else if l.busy[key.chat] {
		return nil, nil, "", errShelfBusy
	}
	path, err := l.path(key.card, key.chat)
	if err != nil {
		return nil, nil, "", err
	}
	t, err := readTree(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, "", errScriptStale
	}
	if err != nil {
		return nil, nil, "", errShelfStorage
	}
	if (key.reply != "" || key.sent != "") &&
		(!l.scriptOffer.matchesList(key, digests) || l.scriptOffer.leaf != t.leaf() || t.protectedBranch(t.leaf())) {
		return nil, nil, "", errScriptStale
	}
	// A binding can introduce secret slots without touching the chat tree.
	host, err := l.hostGameplay(path, t)
	if errors.Is(err, errDirectorProtected) || host.story != nil && host.story.protected {
		return nil, nil, "", errScriptProtected
	}
	if err != nil {
		return nil, nil, "", err
	}
	catalog, err := l.chatScripts(key.card, key.chat, "", t)
	if err != nil {
		return nil, nil, "", err
	}
	var selected []Script
	for _, s := range catalog.Scripts {
		if s.Digest == digests[len(selected)] && s.hasButton(key.button) {
			selected = append(selected, s)
			if len(selected) == len(digests) {
				return selected, t, path, nil
			}
		}
	}
	return nil, nil, "", errScriptStale
}
