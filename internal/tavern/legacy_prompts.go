package tavern

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unicode/utf8"
)

type legacyPromptSettings struct {
	StateEnabled    json.RawMessage
	UserName        string
	Persona         *string
	PersonaInPrompt *bool
	Preset          json.RawMessage
	PresetOverrides json.RawMessage
}

func (s legacyPromptSettings) overrides(base GenerationParams) GenerationParams {
	if s.PresetOverrides == nil {
		return base
	}
	// Objects merge by key. An explicit null or scalar replaces the entire carrier.
	var values map[string]any
	if json.Unmarshal(s.PresetOverrides, &values) != nil || values == nil {
		return GenerationParams{}
	}
	return base.overlay(generationParams(values))
}

type legacyProfiles struct {
	DefaultPersonaID string
	Personas         []Persona
}

const personaIndex = "personas/index.json"
const profileSnapshot = ".profiles"

// Legacy profile documents can carry arbitrary metadata and caller-owned
// avatar paths. Retain only the fields used by the prompt engine.
func snapshotProfiles(dir string, raw []byte) error {
	var source struct {
		Version          int
		DefaultPersonaID string
		Personas         []struct {
			ID                  string
			Name                *string
			Description         string
			DescriptionPosition int
		}
	}
	if !utf8.Valid(raw) || json.Unmarshal(raw, &source) != nil || source.Version != 1 || source.Personas == nil {
		return errBackup
	}
	result := legacyProfiles{DefaultPersonaID: source.DefaultPersonaID}
	seen := map[string]bool{}
	for _, row := range source.Personas {
		if row.ID == "" || row.Name == nil || seen[row.ID] {
			return errBackup
		}
		seen[row.ID] = true
		if row.DescriptionPosition == 1 {
			row.DescriptionPosition = 0
		}
		result.Personas = append(result.Personas, Persona{row.ID, *row.Name, row.Description, row.DescriptionPosition})
	}
	if source.DefaultPersonaID != "" && !seen[source.DefaultPersonaID] {
		return errBackup
	}
	return os.WriteFile(filepath.Join(dir, profileSnapshot), encoded(result), 0600)
}

func (m *migration) stagePromptRecord(kind, id string, record any) error {
	folder := filepath.Join(m.root, kind)
	if info, err := os.Lstat(folder); err == nil && !info.IsDir() || err != nil && !errors.Is(err, os.ErrNotExist) {
		return errStale
	}
	dst := filepath.Join(folder, id+".json")
	if info, err := os.Lstat(dst); err == nil {
		if !info.Mode().IsRegular() {
			return errStale
		}
		m.preview.Skipped++
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	path := filepath.Join(m.snapshot, "."+kind+"-"+id)
	if err := save(path, encoded(record)); err != nil {
		return err
	}
	m.moves = append(m.moves, move{path, dst})
	switch kind {
	case "presets":
		m.preview.Presets++
	case "regexes":
		m.preview.Regexes += len(record.([]regexRule))
	default:
		m.preview.Personas++
	}
	return nil
}

type legacyPrompts struct {
	presets        map[string]string
	profiles       map[string]Persona
	defaultPreset  string
	defaultProfile Persona
}

func (m *migration) loadPrompts(ctx context.Context, db *sql.DB, defaults worldDefaults) error {
	p := &m.prompts
	p.profiles = map[string]Persona{}
	raw, err := os.ReadFile(filepath.Join(m.snapshot, profileSnapshot))
	if err == nil {
		var index legacyProfiles
		if json.Unmarshal(raw, &index) != nil {
			return errBackup
		}
		for _, profile := range index.Personas {
			old := profile.ID
			profile.ID = legacyID("persona", old)
			p.profiles[old] = profile
			if err = m.stagePromptRecord("personas", profile.ID, profile); err != nil {
				return err
			}
		}
		p.defaultProfile = p.profiles[index.DefaultPersonaID]
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if defaults.Preset != nil {
		p.defaultPreset = legacyID("global-preset", string(encoded(defaults.Preset)))
		if err = m.stagePromptRecord("presets", p.defaultPreset, defaults.Preset); err != nil {
			return err
		}
	}
	if m.preview.Version < 2 {
		return nil
	}
	// The current raw_json holds edits. source_text, reports and envelope
	// may contain private connection settings and are deliberately not loaded.
	rows, err := db.QueryContext(ctx, "SELECT id,name,raw_json FROM presets ORDER BY id")
	if err != nil {
		return errDatabase
	}
	defer rows.Close()
	p.presets = map[string]string{}
	for rows.Next() {
		var old, name, raw string
		if rows.Scan(&old, &name, &raw) != nil || old == "" {
			return errDatabase
		}
		preset, err := parsePreset(name, []byte(raw), true)
		if err != nil {
			return errDatabase
		}
		id := legacyID("preset", old)
		p.presets[old] = id
		if err = m.stagePromptRecord("presets", id, preset); err != nil {
			return err
		}
	}
	if rows.Err() != nil {
		return errDatabase
	}
	var selected sql.NullString
	err = db.QueryRowContext(ctx, "SELECT default_preset_id FROM preset_preferences WHERE singleton=1").Scan(&selected)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return errDatabase
	}
	if id := p.presets[selected.String]; id != "" {
		p.defaultPreset = id
	}
	return nil
}

func (m *migration) promptChoice(chat oldChat, local legacyPromptSettings, defaults worldDefaults) (PromptChoice, error) {
	p := &m.prompts
	choice := PromptChoice{PresetID: p.presets[chat.preset.String], Persona: p.profiles[chat.persona.String]}
	if choice.PresetID == "" {
		if local.Preset != nil {
			if string(local.Preset) != "null" {
				preset, err := parsePreset(cmp.Or(chat.title, "Chat"), local.Preset, true)
				if err != nil {
					return PromptChoice{}, errDatabase
				}
				choice.PresetID = legacyID("chat-preset", chat.id)
				if err = m.stagePromptRecord("presets", choice.PresetID, preset); err != nil {
					return PromptChoice{}, err
				}
			}
		} else {
			choice.PresetID = p.defaultPreset
		}
	}
	if choice.Persona.ID == "" {
		choice.Persona = p.defaultProfile
	}
	if choice.Persona.ID == "" {
		choice.Persona = defaults.Profile
		if local.Persona != nil {
			choice.Persona.Description = *local.Persona
		}
		if local.PersonaInPrompt != nil {
			choice.Persona.DescriptionPosition = 0
			if !*local.PersonaInPrompt {
				choice.Persona.DescriptionPosition = 9
			}
		}
	}
	return choice, nil
}
