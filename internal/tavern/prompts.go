package tavern

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Persona struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Description         string `json:"description"`
	DescriptionPosition int    `json:"descriptionPosition"`
}

type Preset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Preview string `json:"preview"`
}

type PromptChoice struct {
	PresetID string  `json:"presetId"`
	Persona  Persona `json:"persona"`
}

type PromptSettings struct {
	User     string       `json:"user"`
	Choice   PromptChoice `json:"choice"`
	Presets  []Preset     `json:"presets"`
	Personas []Persona    `json:"personas"`
}

var (
	errPreset        = errors.New("tavern/invalid-preset")
	errPersona       = errors.New("tavern/invalid-persona")
	errUnknownPreset = errors.New("tavern/unknown-preset")
	errPromptBudget  = errors.New("tavern/prompt-budget")
)

// A choice is a snapshot for this chat, shared by its branches. Historical
// speaker names and the original JSONL header are never relabelled.
func (n node) prompts() PromptChoice {
	if n.Prompts != nil {
		return *n.Prompts
	}
	var choice PromptChoice
	if n.WorldConfig != nil {
		choice.Persona.Description = n.WorldConfig.Persona
	}
	return choice
}

func (n node) user() string {
	return cmp.Or(n.prompts().Persona.Name, n.text("user_name"), "User")
}

func (l *Library) ImportPreset(name string, raw []byte) (Preset, error) {
	p, err := parsePreset(name, raw, false)
	if err != nil {
		return Preset{}, err
	}
	id := rand.Text()
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.root()
	if err != nil {
		return Preset{}, err
	}
	dir := filepath.Join(root, "presets")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return Preset{}, err
	}
	if err = save(filepath.Join(dir, id+".json"), encoded(p)); err != nil {
		return Preset{}, err
	}
	return p.preview(id), nil
}

func (l *Library) readPreset(id string) (*promptPreset, error) {
	if id == "" {
		return nil, nil
	}
	if !idPattern.MatchString(id) {
		return nil, errUnknownPreset
	}
	root, err := l.root()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(filepath.Join(root, "presets", id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, errUnknownPreset
	}
	if err != nil {
		return nil, err
	}
	var p promptPreset
	if json.Unmarshal(b, &p) != nil || p.Name == "" {
		return nil, errPreset
	}
	return &p, nil
}

func (l *Library) Prompts(cardID, id string) (PromptSettings, error) {
	return l.promptSettings(cardID, id, nil)
}

func (l *Library) SetPrompts(cardID, id string, choice PromptChoice) (PromptSettings, error) {
	return l.promptSettings(cardID, id, &choice)
}

func (l *Library) promptSettings(cardID, id string, next *PromptChoice) (PromptSettings, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if next != nil && l.busy[id] {
		return PromptSettings{}, errors.New("tavern/chat-busy")
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return PromptSettings{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return PromptSettings{}, err
	}
	root, err := l.root()
	if err != nil {
		return PromptSettings{}, err
	}
	out := PromptSettings{Presets: []Preset{}, Personas: []Persona{}}
	for _, kind := range []string{"presets", "personas"} {
		dir := filepath.Join(root, kind)
		items, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return PromptSettings{}, err
		}
		for _, item := range items {
			key, ok := strings.CutSuffix(item.Name(), ".json")
			if !ok || !idPattern.MatchString(key) {
				continue
			}
			if kind == "presets" {
				p, err := l.readPreset(key)
				if err != nil {
					return PromptSettings{}, err
				}
				out.Presets = append(out.Presets, p.preview(key))
			} else {
				data, err := os.ReadFile(filepath.Join(dir, item.Name()))
				if err != nil {
					return PromptSettings{}, err
				}
				var p Persona
				if json.Unmarshal(data, &p) != nil || p.ID != key {
					return PromptSettings{}, errPersona
				}
				out.Personas = append(out.Personas, p)
			}
		}
	}
	slices.SortStableFunc(out.Presets, func(a, b Preset) int { return strings.Compare(a.Name, b.Name) })
	slices.SortStableFunc(out.Personas, func(a, b Persona) int { return strings.Compare(a.Name, b.Name) })
	if next != nil {
		if next.PresetID != "" && !slices.ContainsFunc(out.Presets, func(p Preset) bool { return p.ID == next.PresetID }) {
			return PromptSettings{}, errUnknownPreset
		}
		profile := &next.Persona
		if profile.DescriptionPosition == 1 {
			profile.DescriptionPosition = 0
		}
		if profile.ID != "" {
			index := slices.IndexFunc(out.Personas, func(p Persona) bool { return p.ID == profile.ID })
			if index < 0 {
				return PromptSettings{}, errPersona
			}
			if *profile != out.Personas[index] {
				profile.ID = ""
			}
		}
		t[0].Prompts = next
		if err = save(path+".tree", encoded(t)); err != nil {
			return PromptSettings{}, err
		}
	}
	out.User = t[0].user()
	out.Choice = t[0].prompts()
	return out, nil
}
