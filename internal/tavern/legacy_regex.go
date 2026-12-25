package tavern

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"
)

const regexLibraryFile = "regex-library.json"

// Never adopt managedRegexScripts from settings. The verified v1 file owns
// that part of the collection. Neither script sources nor diagnostics travel.
func snapshotRegexLibrary(dst string, raw []byte) error {
	var doc struct {
		Version int
		Scripts []struct {
			ID, SourceText *string
			ImportedAt     string
			Raw            map[string]any
			Diagnostics    []struct {
				Status              string
				Path, Code, Message *string
			}
		}
	}
	if !utf8.Valid(raw) || json.Unmarshal(raw, &doc) != nil || doc.Version != 1 || doc.Scripts == nil {
		return errBackup
	}
	var rules []regexRule
	seen := map[string]bool{}
	for _, entry := range doc.Scripts {
		if entry.ID == nil || seen[*entry.ID] || entry.SourceText == nil || entry.Raw == nil || entry.Diagnostics == nil {
			return errBackup
		}
		seen[*entry.ID] = true
		if _, err := time.Parse(time.RFC3339Nano, entry.ImportedAt); err != nil {
			if _, err = time.Parse("2006-01-02T15:04:05", entry.ImportedAt); err != nil {
				return errBackup
			}
		}
		for _, d := range entry.Diagnostics {
			if d.Path == nil || d.Code == nil || d.Message == nil {
				return errBackup
			}
			switch d.Status {
			case "incompatible":
				entry.Raw["disabled"] = true
			case "compatible", "deferred", "literalFallback", "skipped":
			default:
				return errBackup
			}
		}
		rules = append(rules, regexRows([]any{entry.Raw})...)
	}
	return os.WriteFile(filepath.Join(dst, ".managed-regex"), encoded(rules), 0600)
}

type regexSettings struct {
	Enabled, Character, Preset *bool
	Disabled                   []string
	Order                      []int
	External                   bool
	Global, Legacy, Managed    []regexRule
}

// Old chat settings override individual keys. Choosing an empty global list
// is distinct from falling back to the earlier "regex" spelling.
func (s regexSettings) overlay(raw json.RawMessage) regexSettings {
	data := worldMap(raw)
	for k, dst := range map[string]**bool{"regexEnabled": &s.Enabled, "characterRegexEnabled": &s.Character, "presetRegexEnabled": &s.Preset} {
		if v, ok := data[k].(bool); ok {
			*dst = &v
		}
	}
	if list, ok := data["disabledCharacterRegex"].([]any); ok {
		s.Disabled = nil
		for _, v := range list {
			if id, ok := v.(string); ok {
				s.Disabled = append(s.Disabled, id)
			}
		}
	}
	if v, ok := data["globalRegexScripts"]; ok {
		s.Global = regexRows(v)
		if v != nil && s.Global == nil {
			s.Global = []regexRule{}
		}
	}
	if v, ok := data["regex"]; ok {
		s.Legacy = regexRows(v)
	}
	if v, ok := data["spresetRuntimeMode"]; ok {
		s.External = v == "external"
	}
	ext, _ := data["extensions"].(map[string]any)
	sp, _ := data["SPreset"].(map[string]any)
	if sp == nil {
		sp, _ = ext["SPreset"].(map[string]any)
	}
	binding, _ := sp["RegexBinding"].(map[string]any)
	if list, _ := binding["activationOrder"].([]any); len(list) == 3 {
		order := []int{}
		for _, v := range list {
			if v == float64(0) || v == float64(1) || v == float64(2) {
				order = append(order, int(v.(float64)))
			}
		}
		if slices.Contains(order, 0) && slices.Contains(order, 1) && slices.Contains(order, 2) {
			s.Order = order
		}
	}
	return s
}

func (m *migration) stageRegex(s regexSettings, character string) (regexProfile, error) {
	profile := regexProfile{Disabled: !enabled(s.Enabled, true), SkipCharacter: !enabled(s.Character, true) || slices.Contains(s.Disabled, character),
		SkipPreset: !enabled(s.Preset, true), External: s.External, Order: s.Order}
	rules := s.Global
	if rules == nil {
		rules = s.Legacy
	}
	if len(rules)+len(s.Managed) == 0 {
		return profile, nil
	}
	rules = slices.Concat(rules, s.Managed)
	profile.Library = legacyID("regex", string(encoded(rules)))
	if m.regexLibraries[profile.Library] {
		return profile, nil
	}
	if m.regexLibraries == nil {
		m.regexLibraries = map[string]bool{}
	}
	m.regexLibraries[profile.Library] = true
	if err := m.stagePromptRecord("regexes", profile.Library, rules); err != nil {
		return profile, err
	}
	return profile, nil
}

func (m *migration) stageRegexDefaults(defaults *worldDefaults) error {
	raw, err := os.ReadFile(filepath.Join(m.snapshot, ".managed-regex"))
	if err == nil {
		if json.Unmarshal(raw, &defaults.Regex.Managed) != nil {
			return errBackup
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for old, card := range m.cards {
		if card.existing {
			continue
		}
		p, err := m.stageRegex(defaults.Regex, old)
		if err != nil {
			return err
		}
		if p.Disabled || p.SkipCharacter || p.SkipPreset || p.External || p.Library != "" || len(p.Order) > 0 {
			if err = save(filepath.Join(card.path, ".regex"), encoded(p)); err != nil {
				return err
			}
		}
	}
	return nil
}
