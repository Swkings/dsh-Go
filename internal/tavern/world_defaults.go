package tavern

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"unicode/utf8"
)

var worldSources = []string{"global", "chat", "persona", "character", "memory"}

type worldDefaults struct {
	StateDisabled bool `json:",omitempty"`
	WorldInfo     worldSettings
	Lorebooks     map[string][]string
	UserName      string
	Profile       Persona
	Preset        *promptPreset
	Overrides     GenerationParams `json:",omitzero"`
	Globals       fields
	Regex         regexSettings
}

const worldDefaultsFile = ".world-defaults"

// settings.json can contain provider configuration. Never stage the original,
// even temporarily. Prompt defaults stay scoped to migrated chats.
func snapshotWorldDefaults(dir string, raw []byte) error {
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	var document fields
	var settings struct {
		legacyPromptSettings
		WorldInfo json.RawMessage
		Lorebooks fields
	}
	if !utf8.Valid(raw) || json.Unmarshal(raw, &document) != nil ||
		document["settings"] != nil && json.Unmarshal(document["settings"], &settings) != nil {
		return errBackup
	}
	cfg := worldDefaults{WorldInfo: defaultWorldSettings(), Lorebooks: map[string][]string{}}
	if string(document["version"]) == "1" {
		cfg.Regex = cfg.Regex.overlay(document["settings"])
	}
	// Only TavernEngine's v1 settings document owns globals. The nested
	// settings and per-chat variables are separate namespaces.
	if values := document["globalVariables"]; values != nil && document["version"] != nil {
		if string(document["version"]) != "1" || json.Unmarshal(values, &cfg.Globals) != nil {
			return errBackup
		}
	}
	cfg.StateDisabled = string(settings.StateEnabled) == "false"
	cfg.UserName = settings.UserName
	cfg.Overrides = settings.overrides(GenerationParams{})
	if settings.Persona != nil {
		cfg.Profile.Description = *settings.Persona
	}
	if settings.PersonaInPrompt != nil && !*settings.PersonaInPrompt {
		cfg.Profile.DescriptionPosition = 9
	}
	if settings.Preset != nil && string(settings.Preset) != "null" {
		preset, err := parsePreset("Default", settings.Preset, true)
		if err != nil {
			return errBackup
		}
		cfg.Preset = &preset
	}
	json.Unmarshal(settings.WorldInfo, &cfg.WorldInfo)
	for _, key := range worldSources {
		var ids []string
		if json.Unmarshal(settings.Lorebooks[key], &ids) == nil && len(ids) > 0 {
			cfg.Lorebooks[key] = ids
		}
	}
	return os.WriteFile(filepath.Join(dir, worldDefaultsFile), encoded(cfg), 0600)
}

func readWorldDefaults(dir string) (worldDefaults, error) {
	cfg := worldDefaults{WorldInfo: defaultWorldSettings(), Lorebooks: map[string][]string{}}
	raw, err := os.ReadFile(filepath.Join(dir, worldDefaultsFile))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil || json.Unmarshal(raw, &cfg) != nil {
		return cfg, errBackup
	}
	return cfg, nil
}

// The metadata selects a single ST book for the chat scope. Explicit
// per-chat lists replace inherited lists, including an explicit empty list.
func (settings legacyWorldSettings) bindings(meta fields, defaults worldDefaults) (map[string][]string, string) {
	bindings := maps.Clone(defaults.Lorebooks)
	var name string
	if raw, ok := meta["world_info"]; ok {
		delete(bindings, "chat")
		if json.Unmarshal(raw, &name) == nil && settings.STLorebookIDs[name] != "" {
			bindings["chat"] = []string{settings.STLorebookIDs[name]}
		}
	}
	maps.Copy(bindings, settings.Lorebooks)
	return bindings, name
}
