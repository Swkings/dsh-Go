package tavern

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	defaultNewGroup   = "[Start a new group chat. Group members: {{group}}]"
	defaultGroupNudge = "[Write the next reply only as {{char}}.]"
)

// Keep prompt fields and the separate inert helper catalog. Provider settings
// and custom headers must never enter a library record or model configuration.
type promptPreset struct {
	Scripts                                           *ScriptCatalog   `json:",omitempty"`
	Params                                            GenerationParams `json:",omitzero"`
	Actions                                           *actionPreset    `json:",omitempty"`
	NewGroup, GroupNudge                              string
	Regex                                             []regexRule `json:",omitempty"`
	SPreset, BoundRegex                               bool        `json:",omitempty"`
	Name                                              string
	Slots                                             []promptSlot
	NewChat, NewExample, Scenario, Personality, World string
	Context, Response                                 int
	Squash                                            bool
}

type actionPreset struct {
	Impersonation, ContinueNudge, Postfix string
	Prefill                               bool
}

var defaultActions = actionPreset{
	Impersonation: "[Write your next reply from the point of view of {{user}}, using the chat history so far as a guideline for the writing style of {{user}}. Don't write as {{char}} or system. Don't describe actions of {{char}}.]",
	ContinueNudge: "[Continue your last message without repeating its original content.]",
	Postfix:       " ",
}

func (p *promptPreset) actions() actionPreset {
	if p == nil || p.Actions == nil {
		return defaultActions
	}
	return *p.Actions
}

type promptSlot struct {
	literal           *literalPrompt
	ID, Role, Content string
	Triggers          []string
	Forbid            bool
	Depth             int
	Order             float64
}

var defaultOrder = []string{"main", "worldInfoBefore", "personaDescription", "charDescription", "charPersonality", "scenario", "nsfw", "worldInfoAfter", "dialogueExamples", "chatHistory", "jailbreak"}

func presetNumber(v any, fallback float64) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f
		}
	}
	return fallback
}

func presetTruthy(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v != ""
	}
	return true
}

func presetText(v any) string {
	if !presetTruthy(v) {
		return ""
	}
	switch v := v.(type) {
	case map[string]any:
		return "[object Object]"
	case []any:
		parts := make([]string, len(v))
		for i, value := range v {
			parts[i] = presetText(value)
		}
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(v)
	}
}

func parsePreset(name string, raw []byte, stored bool) (promptPreset, error) {
	var data map[string]any
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(raw) || json.Unmarshal(raw, &data) != nil || data == nil {
		return promptPreset{}, errPreset
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if strings.EqualFold(filepath.Ext(name), ".json") {
		name = name[:len(name)-5]
	}
	if strings.EqualFold(filepath.Ext(name), ".dsh-preset") {
		name = name[:len(name)-len(".dsh-preset")]
	}
	if name == "." {
		name = ""
	}
	if data["format"] == "dsh-preset-enhance" {
		envelope, _ := data["preset"].(map[string]any)
		if data["version"] != float64(1) || envelope["format"] != "sillytavern" {
			return promptPreset{}, errPreset
		}
		meta, _ := data["metadata"].(map[string]any)
		if label, ok := meta["name"].(string); ok && strings.TrimSpace(label) != "" {
			name = label
		}
		data, _ = envelope["data"].(map[string]any)
		if data == nil {
			return promptPreset{}, errPreset
		}
	}
	read := func(key, fallback string) string {
		if text, ok := data[key].(string); ok {
			return text
		}
		return fallback
	}
	actions := defaultActions
	actions.Impersonation = read("impersonation_prompt", actions.Impersonation)
	actions.ContinueNudge = read("continue_nudge_prompt", actions.ContinueNudge)
	actions.Prefill = presetTruthy(data["continue_prefill"])
	if postfix, ok := data["continue_postfix"]; ok {
		actions.Postfix = worldString(postfix)
	}
	params := generationParams(data)
	p := promptPreset{
		Params:      params,
		Actions:     &actions,
		Name:        cmp.Or(strings.TrimSpace(name), "未命名预设"),
		NewChat:     read("new_chat_prompt", "[Start a new Chat]"),
		NewGroup:    read("new_group_chat_prompt", defaultNewGroup),
		GroupNudge:  read("group_nudge_prompt", defaultGroupNudge),
		NewExample:  read("new_example_chat_prompt", "[Example Chat]"),
		Scenario:    read("scenario_format", ""),
		Personality: read("personality_format", ""),
		World:       read("wi_format", ""),
		Context:     *cmp.Or(params.Context, new(macroContextTokens)),
		Response:    *cmp.Or(params.Response, new(macroResponseTokens)),
		Squash:      presetTruthy(data["squash_system_messages"]),
	}
	p.Regex, p.SPreset, p.BoundRegex = presetRegex(data)
	if rows := extensionScripts(data); rows != nil {
		p.Scripts = &ScriptCatalog{}
		p.Scripts.collect(rows, "preset", "")
	}
	order, err := presetOrder(data["prompt_order"])
	if err != nil {
		return promptPreset{}, err
	}
	definitions := map[string]promptSlot{}
	for _, id := range append(slices.Clone(defaultOrder), "enhanceDefinitions") {
		definitions[id] = promptSlot{ID: id, Role: "system", Depth: -1}
	}
	main := definitions["main"]
	main.Content = "Write {{char}}'s next reply in a fictional chat between {{charIfNotGroup}} and {{user}}."
	definitions["main"] = main
	enhance := definitions["enhanceDefinitions"]
	enhance.Content = "If you have more knowledge of {{char}}, add to the character's lore and personality to enhance them but keep the Character Sheet's definitions absolute."
	definitions["enhanceDefinitions"] = enhance
	rawPrompts, present := data["prompts"]
	prompts, ok := rawPrompts.([]any)
	if present && !ok {
		return promptPreset{}, errPreset
	}
	seen := map[string]bool{}
	for _, row := range prompts {
		entry, _ := row.(map[string]any)
		id, _ := entry["identifier"].(string)
		// Old setPreset accepted malformed entries outside the active
		// collection. They must not invalidate the rest of an old chat.
		if stored && !slices.Contains(order, id) {
			continue
		}
		if id == "" || seen[id] {
			return promptPreset{}, errPreset
		}
		seen[id] = true
		role := "system"
		if v, ok := entry["role"]; ok {
			role = strings.ToLower(strings.TrimSpace(presetText(v)))
		}
		if role == "model" {
			role = "assistant"
		}
		if role != "system" && role != "assistant" && role != "user" {
			return promptPreset{}, errPreset
		}
		slot := promptSlot{
			ID: id, Role: role, Content: presetText(entry["content"]),
			Forbid: entry["forbid_overrides"] == true,
			Depth:  -1, Order: presetNumber(entry["injection_order"], 100),
		}
		if triggers, ok := entry["injection_trigger"].([]any); ok && len(triggers) > 0 {
			for _, v := range triggers {
				if v == "normal" || v == "regenerate" || v == "continue" || v == "impersonate" {
					slot.Triggers = append(slot.Triggers, v.(string))
				}
			}
			if len(slot.Triggers) == 0 {
				delete(definitions, id)
				continue
			}
		}
		position := 0.0
		if v, ok := entry["injection_position"]; ok {
			position = presetNumber(v, -1)
		}
		if position != 0 && position != 1 {
			return promptPreset{}, errPreset
		}
		depth := -1.0
		if v, ok := entry["injection_depth"]; ok {
			depth = presetNumber(v, -1)
			if depth < 0 || depth != math.Trunc(depth) {
				return promptPreset{}, errPreset
			}
		}
		if position == 1 && id != "chatHistory" {
			if depth < 0 || depth > 10000 {
				delete(definitions, id)
				continue
			}
			slot.Depth = int(depth)
		} else if _, builtin := definitions[id]; !builtin && entry["system_prompt"] == true {
			continue
		}
		definitions[id] = slot
	}
	for _, id := range []string{"main", "nsfw", "jailbreak"} {
		if text := read(id+"_prompt", ""); text != "" {
			if slot, ok := definitions[id]; ok {
				slot.Content = text
				definitions[id] = slot
			}
		}
	}
	for _, id := range order {
		if slot, ok := definitions[id]; ok {
			p.Slots = append(p.Slots, slot)
		}
	}
	return p, nil
}

func presetOrder(v any) ([]string, error) {
	groups, ok := v.([]any)
	if v != nil && !ok {
		return nil, errPreset
	}
	order := defaultOrder
	found := false
	for _, group := range groups {
		entry, ok := group.(map[string]any)
		if !ok {
			return nil, errPreset
		}
		rows, ok := entry["order"].([]any)
		if entry["order"] != nil && !ok {
			return nil, errPreset
		}
		var enabled []string
		seen := map[string]bool{}
		for _, row := range rows {
			item, _ := row.(map[string]any)
			key, _ := item["identifier"].(string)
			if key == "" || seen[key] {
				return nil, errPreset
			}
			seen[key] = true
			if presetTruthy(item["enabled"]) {
				enabled = append(enabled, key)
			}
		}
		if !found && presetText(entry["character_id"]) == "100001" {
			// Marker preparation appends missing character and world slots.
			// Explicitly disabled entries stay disabled.
			for _, id := range []string{"worldInfoBefore", "worldInfoAfter", "charDescription", "charPersonality", "scenario", "personaDescription"} {
				if !seen[id] {
					enabled = append(enabled, id)
				}
			}
			order, found = enabled, true
		}
	}
	return order, nil
}

func (p promptPreset) preview(id string) Preset {
	var parts []string
	for _, slot := range p.Slots {
		text := slot.Content
		switch slot.ID {
		case "chatHistory":
			text = p.NewChat + "\n{{chatHistory}}"
		case "dialogueExamples":
			text = p.NewExample + "\n{{dialogueExamples}}"
		case "charPersonality":
			text = cmp.Or(p.Personality, "{{charPersonality}}")
		case "scenario":
			text = cmp.Or(p.Scenario, "{{scenario}}")
		case "worldInfoBefore", "worldInfoAfter":
			text = strings.ReplaceAll(cmp.Or(p.World, "{0}"), "{0}", "{{"+slot.ID+"}}")
		case "personaDescription", "charDescription":
			text = "{{" + slot.ID + "}}"
		}
		if text != "" {
			parts = append(parts, "["+slot.Role+"] "+strings.TrimSpace(text))
		}
	}
	return Preset{id, p.Name, strings.Join(parts, "\n\n")}
}
