package tavern

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"unicode/utf8"
)

// The portable DSH node snapshot overrides SQL state. The chat header's
// variables describe just the selected terminal, not every swipe in a file.
func (n node) macroState() fields {
	var data struct{ DSHGo struct{ TavernState fields } }
	json.Unmarshal(n.Row["extra"], &data)
	return data.DSHGo.TavernState
}

func (n node) putMacroState(snapshot fields) error {
	if len(snapshot) == 0 {
		return nil
	}
	extra, own, state := fields{}, fields{}, fields{}
	if data := n.Row["extra"]; data != nil && string(data) != "null" && json.Unmarshal(data, &extra) != nil {
		return errors.New("tavern/invalid-extra")
	}
	if data := extra["dshgo"]; data != nil && string(data) != "null" && json.Unmarshal(data, &own) != nil {
		return errors.New("tavern/invalid-extra")
	}
	if data := own["tavernState"]; data != nil && string(data) != "null" && json.Unmarshal(data, &state) != nil {
		return errors.New("tavern/invalid-extra")
	}
	maps.Copy(state, snapshot)
	own["tavernState"] = encoded(state)
	extra["dshgo"] = encoded(own)
	n.Row["extra"] = encoded(extra)
	return nil
}

func (t tree) bindHeaderVars(leaf int) error {
	if leaf == 0 {
		return nil
	}
	var meta fields
	if json.Unmarshal(t[0].Row["chat_metadata"], &meta) != nil || meta["variables"] == nil {
		return nil
	}
	if t[leaf].macroState()["variables"] == nil {
		if err := t[leaf].putMacroState(fields{"variables": meta["variables"]}); err != nil {
			return err
		}
	}
	delete(meta, "variables")
	t[0].Row["chat_metadata"] = encoded(meta)
	return nil
}

func (m *macroContext) bindState(t tree, leaf int, id string) {
	var meta struct {
		Variables macroVars
		ChatID    *string  `json:"main_chat"`
		Hash      *float64 `json:"chat_id_hash"`
		Reroll    any      `json:"pick_reroll_seed"`
	}
	json.Unmarshal(t[0].Row["chat_metadata"], &meta)
	m.chatID, m.reroll, m.chatHash = id, meta.Reroll, meta.Hash
	if meta.ChatID != nil {
		m.chatID = *meta.ChatID
	}
	if leaf == 0 {
		if meta.Variables != nil {
			m.local = meta.Variables
			m.hadVars = true
		}
		return
	}
	state := t[leaf].macroState()
	if state["stChatId"] != nil {
		json.Unmarshal(state["stChatId"], &m.chatID)
	}
	if state["stChatIdHash"] != nil {
		json.Unmarshal(state["stChatIdHash"], &m.chatHash)
	}
	if state["variables"] != nil {
		m.hadVars = true
		json.Unmarshal(state["variables"], &m.local)
		if m.local == nil {
			m.local = macroVars{}
		}
	}
}

func (m *macroContext) snapshot() fields {
	if len(m.local) == 0 && m.chatHash == nil && !m.hadVars {
		return nil
	}
	return fields{"variables": encoded(m.local), "stChatIdHash": encoded(m.chatHash), "stChatId": encoded(m.chatID)}
}

func (l *Library) chatMacros(cardID, id string, t tree, leaf int) (macroContext, macroVars, error) {
	group, err := l.roster(t[0].Group)
	if err != nil {
		return macroContext{}, nil, err
	}
	packs, err := l.capturePacks(cardID, id, group, false)
	if err != nil {
		return macroContext{}, nil, err
	}
	return l.actorMacros(cardID, id, t, leaf, group, packs)
}

func (l *Library) actorMacros(cardID, id string, t tree, leaf int, group *groupRoster, packs *packTurn) (macroContext, macroVars, error) {
	var card macroCard
	if group != nil {
		card = group.cards[cardID]
	}
	if card.ID == "" {
		var err error
		card, err = l.macroCard(cardID)
		if err != nil {
			return macroContext{}, nil, err
		}
	}
	globals, err := l.globalVars()
	if err != nil {
		return macroContext{}, nil, err
	}
	m := newMacros(card, t[0].user())
	m.group = group
	m.packs, m.packSources = packs, packs.sources
	m.global = maps.Clone(globals)
	m.bindState(t, leaf, id)
	m.preset, err = l.readPreset(t[0].prompts().PresetID)
	if err != nil {
		return macroContext{}, nil, err
	}
	if params := t[0].effectiveParams(m.preset); params.Context != nil {
		// A chat-local budget also needs ST history trimming when no
		// library preset was selected. Only this turn's copy is adjusted.
		if m.preset == nil {
			p, err := parsePreset("", []byte("{}"), false)
			if err != nil {
				return macroContext{}, nil, err
			}
			m.preset = &p
		}
		m.preset.Params = params
		m.preset.Context, m.preset.Response = *params.Context, *params.Response
		m.contextTokens, m.responseTokens = m.preset.Context, m.preset.Response
	}
	err = m.bindRegex(l, t[0])
	return m, globals, err
}

func (m *macroContext) bindRegex(l *Library, header node) error {
	profile := m.profile
	if header.Regex != nil {
		profile = *header.Regex
	}
	return m.configureRegex(l, profile)
}

const globalsFile = "variables.json"

var errGlobalStorage = errors.New("tavern/storage")

// Only macro-owned global state is shared between chats. The migration
// projects it separately from model profiles and per-chat metadata.
func (l *Library) globalVars() (macroVars, error) {
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(root, globalsFile))
	if errors.Is(err, os.ErrNotExist) {
		return macroVars{}, nil
	}
	if err != nil {
		return nil, err
	}
	return parseGlobals(raw)
}

func parseGlobals(raw []byte) (macroVars, error) {
	var v macroVars
	if !utf8.Valid(raw) || json.Unmarshal(raw, &v) != nil || v == nil {
		return nil, errGlobalStorage
	}
	return v, nil
}

// Caller holds l.mu. Long model requests work on detached snapshots, so
// an overlapping turn must never overwrite a newer global variable value.
func (l *Library) saveGlobals(before, after macroVars) (string, error) {
	if reflect.DeepEqual(before, after) {
		return "", nil
	}
	current, err := l.globalVars()
	if err != nil {
		return "", err
	}
	if !reflect.DeepEqual(current, before) {
		return "", errors.New("tavern/chat-busy")
	}
	root, err := l.root()
	if err != nil {
		return "", err
	}
	globals := filepath.Join(root, globalsFile)
	if err = save(globals, encoded(after)); err != nil {
		return "", err
	}
	return globals, nil
}

func (l *Library) saveTurn(path string, data []byte, before, after macroVars) error {
	globals, err := l.saveGlobals(before, after)
	if err != nil {
		return err
	}
	if err = save(path, data); err != nil && globals != "" {
		return errors.Join(err, save(globals, encoded(before)))
	}
	return err
}
