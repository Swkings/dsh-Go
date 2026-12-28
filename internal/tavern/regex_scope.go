package tavern

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

type regexProfile struct {
	Disabled, SkipCharacter, SkipPreset, External bool
	Order                                         []int  `json:",omitempty"`
	Library                                       string `json:",omitempty"`
}

func presetRegex(data map[string]any) ([]regexRule, bool, bool) {
	ext, _ := data["extensions"].(map[string]any)
	native := regexRows(ext["regex_scripts"])
	if data["dsh_spreset_runtime"] == "external" {
		return native, false, false
	}
	config, sp := ext["SPreset"].(map[string]any)
	prompts, _ := data["prompts"].([]any)
	var bindings string
	for _, v := range prompts {
		p, _ := v.(map[string]any)
		text, _ := p["content"].(string)
		switch p["identifier"] {
		case "SPresetSettings":
			if !sp {
				sp = text == "" || json.Unmarshal([]byte(text), &config) == nil && config != nil
			}
		case "regexes-bindings":
			bindings = text
		}
	}
	if len(native) > 0 {
		return native, sp, false
	}
	binding, _ := config["RegexBinding"].(map[string]any)
	rows, _ := binding["regexes"].([]any)
	if len(rows) == 0 && bindings != "" {
		json.Unmarshal([]byte(bindings), &rows)
	}
	if orders, ok := data["prompt_order"].([]any); ok && len(orders) > 1 {
		order, _ := orders[1].(map[string]any)
		old, _ := order["xiaobai_ext"].(map[string]any)
		group, _ := old["regexBindings"].(map[string]any)
		legacy, _ := group["scripts"].([]any)
		for _, v := range legacy {
			row, _ := v.(map[string]any)
			if !slices.ContainsFunc(rows, func(i any) bool { r, _ := i.(map[string]any); return presetText(r["id"]) == presetText(row["id"]) }) {
				rows = append(rows, v)
			}
		}
	}
	return regexRows(rows), sp, len(rows) > 0
}

func (m *macroContext) configureRegex(l *Library, profile regexProfile) error {
	if profile.Disabled {
		return nil
	}
	sp := m.preset != nil && m.preset.SPreset && !profile.External
	order := []int{0, 2, 1}
	if sp {
		order = profile.Order
		if len(order) == 0 {
			order = []int{2, 0, 1}
		}
	}
	for _, source := range order {
		switch source {
		case 0:
			if profile.Library != "" {
				root, err := l.root()
				if err != nil {
					return err
				}
				if !idPattern.MatchString(profile.Library) {
					return errBackup
				}
				raw, err := os.ReadFile(filepath.Join(root, "regexes", profile.Library+".json"))
				if err != nil {
					return err
				}
				var rows []regexRule
				if json.Unmarshal(raw, &rows) != nil {
					return errBackup
				}
				m.regex.add(rows, sp)
			}
			if err := m.addPackRegex("global"); err != nil {
				return err
			}
		case 1:
			if !profile.SkipCharacter {
				m.regex.add(m.rules, false)
				if err := m.addPackRegex("character"); err != nil {
					return err
				}
			}
		case 2:
			if m.preset != nil && !profile.SkipPreset && !(profile.External && m.preset.BoundRegex) {
				m.regex.add(m.preset.Regex, false)
			}
		}
	}
	return m.addPackRegex("chat")
}

func (card *macroCard) readProfile(dir string) error {
	raw, err := os.ReadFile(filepath.Join(dir, ".regex"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, &card.profile)
}

func (m *macroContext) regexExpand(text, override string, escape bool) string {
	if override != "" {
		prev, group := m.Nickname, m.group
		m.Nickname, m.group = override, nil
		defer func() { m.Nickname, m.group = prev, group }()
	}
	return m.transform(text, false, nil, escape)
}

func (n node) isNarrator() bool {
	if n.Narrator {
		return true
	}
	// Portable chatJsonl roles take precedence over the ordinary ST type hint.
	var extra struct {
		Type  string
		DSHGo struct {
			ChatJSONL struct {
				Version int
				Role    string
			}
		}
	}
	if json.Unmarshal(n.Row["extra"], &extra) != nil {
		return false
	}
	if saved := extra.DSHGo.ChatJSONL; saved.Version == 1 {
		switch saved.Role {
		case "narrator":
			return true
		case "system", "character":
			return false
		}
	}
	return extra.Type == "narrator"
}

func (n node) placement() int {
	if n.role() == "user" {
		return regexUser
	}
	if n.isNarrator() {
		return regexNarrator
	}
	return regexAI
}

// Construct each display projection in independent variable maps. A rendering
// pass must never change the raw message, other floors or a later prompt.
func (l *Library) displayChat(cardID, id string, t tree, previous regexSet) (Chat, error) {
	chat := t.chat(id)
	leaf := 0
	for t[leaf].Next != 0 {
		leaf = t[leaf].Next
	}
	m, _, err := l.chatMacros(cardID, id, t, leaf)
	if err != nil {
		return Chat{}, err
	}
	if len(m.regex) == 0 && m.group == nil {
		return chat, nil
	}
	m.history(t, chat)
	actors := map[string]*macroContext{cardID: &m}
	for i, item := range chat.Messages {
		branch := &chat.Branches[i]
		actor := &m
		if speaker := branch.SpeakerID; m.group != nil && speaker != "" {
			actor = actors[speaker]
			if actor == nil {
				member := m
				member.macroCard = m.group.cards[speaker]
				if member.ID == "" {
					member.macroCard, err = l.macroCard(speaker)
					if errors.Is(err, os.ErrNotExist) {
						continue
					}
					if err != nil {
						return Chat{}, err
					}
				}
				member.regex = nil
				if err = member.bindRegex(l, t[0]); err != nil {
					return Chat{}, err
				}
				actor = &member
				actors[speaker] = actor
			}
		}
		fn := regexCall{phase: displayOnly, placement: t[branch.Node].placement()}
		if fn.placement == regexUser {
			fn.speaker = m.user
		}
		depth := float64(len(chat.Messages) - i - 1)
		fn.depth = &depth
		if !slices.ContainsFunc(actor.regex, func(r regexProgram) bool { return r.eligible(fn) }) {
			continue
		}
		local := *actor
		local.local, local.global = maps.Clone(m.local), maps.Clone(m.global)
		rendered := local.applyRegex(item.Content, fn)
		if rendered != item.Content {
			branch.Display = &rendered
		}
	}
	// Capture unsupported dynamic patterns that could only be evaluated while
	// processing the turn. This warning is ephemeral, not part of a JSONL row.
	applied := m.regex
	if actor := actors[t[leaf].SpeakerID]; actor != nil {
		applied = actor.regex
	}
	for i, prior := range previous {
		if prior.skipped && i < len(applied) {
			applied[i].skipped = true
		}
	}
	for _, actor := range actors {
		chat.RegexSkipped += actor.regex.skipped()
	}
	return chat, nil
}
