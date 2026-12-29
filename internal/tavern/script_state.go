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
func (t tree) saveScriptVariables(path string, before, after map[string]any) (bool, error) {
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
	raw, err := json.Marshal(t)
	if err != nil || save(path+".tree", raw) != nil {
		return false, errShelfStorage
	}
	return true, nil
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
	if l.busy[key.chat] {
		return Script{}, nil, "", errShelfBusy
	}
	path, err := l.path(key.card, key.chat)
	if err != nil {
		return Script{}, nil, "", err
	}
	t, err := readTree(path)
	if errors.Is(err, os.ErrNotExist) {
		return Script{}, nil, "", errScriptStale
	}
	if err != nil {
		return Script{}, nil, "", errShelfStorage
	}
	if key.reply != "" || key.sent != "" {
		if !l.scriptOffer.matches(key) || l.scriptOffer.leaf != t.leaf() || t.protectedBranch(t.leaf()) {
			return Script{}, nil, "", errScriptStale
		}
		var host hostGameplay
		host, err = l.hostGameplay(path, t)
		if err == nil && host.story != nil && host.story.protected {
			return Script{}, nil, "", errScriptProtected
		}
	} else {
		_, _, err = l.directorCard(path)
	}
	if errors.Is(err, errDirectorProtected) {
		return Script{}, nil, "", errScriptProtected
	}
	if err != nil {
		return Script{}, nil, "", err
	}
	catalog, err := l.chatScripts(key.card, key.chat, "", t)
	if err != nil {
		return Script{}, nil, "", err
	}
	for _, s := range catalog.Scripts {
		if s.Digest == key.digest && s.hasButton(key.button) {
			return s, t, path, nil
		}
	}
	return Script{}, nil, "", errScriptStale
}
