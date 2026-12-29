package dsh

import (
	"encoding/json"
	"io"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
	"go.yaml.in/yaml/v3"
)

const presetPersona = "@deepseek-ai/dsh-persona"

type PresetSwitch struct {
	ID      string `json:"id"`
	Module  string `json:"module"`
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
}

type PresetTemplate struct {
	Source     string         `json:"source"`
	HasPersona bool           `json:"hasPersona"`
	Prompt     string         `json:"prompt"`
	Complete   bool           `json:"complete"`
	Rows       []PresetSwitch `json:"rows"`
}

// Only inspect literal fields in the entry list. In particular, do not
// evaluate !!js or dereference YAML aliases supplied by a Host.
func presetYAML(source string) (*yaml.Node, error) {
	reader := yaml.NewDecoder(strings.NewReader(source))
	var doc, extra yaml.Node
	if reader.Decode(&doc) != nil || reader.Decode(&extra) != io.EOF || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.SequenceNode {
		return nil, errPresetSource
	}
	return doc.Content[0], nil
}

func presetField(node *yaml.Node, key string) *yaml.Node {
	if node != nil && node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

func presetString(node *yaml.Node) string {
	if node != nil && node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str" {
		return node.Value
	}
	return ""
}

func literalPresetValue(node *yaml.Node, tag string) bool {
	return node == nil || node.Kind == yaml.ScalarNode && node.Anchor == "" && node.ShortTag() == tag
}

func presetTrue(node *yaml.Node) bool {
	return node != nil && node.ShortTag() == "!!bool" && strings.EqualFold(node.Value, "true")
}

func presetKind(id, module string, config *yaml.Node) string {
	names := module
	if config != nil && config.Kind == yaml.SequenceNode {
		for _, child := range config.Content {
			names += " " + presetString(presetField(child, "name"))
		}
	}
	if strings.Contains(names, "skill") {
		return "skill"
	}
	if strings.HasPrefix(id, "tool-") || id == "present" || strings.Contains(names, "dsh-tool-") || strings.Contains(names, "/tools") || strings.Contains(names, "terminal") {
		return "tool"
	}
	return "context"
}

func presetQuote(value string) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// Host documents use block mappings. Splice individual fields so changing a
// switch doesn't re-encode adjacent platform expressions or block scalars.
type presetLines []string

func (lines presetLines) replace(node *yaml.Node, key, value string) error {
	first := node.Content[0]
	if node.Content[len(node.Content)-1].Line > len(lines) {
		return errPresetSource
	}
	field := strings.Repeat(" ", first.Column-1) + key + ": " + value
	for i := 0; i < len(node.Content); i += 2 {
		k, v := node.Content[i], node.Content[i+1]
		if k.Value != key {
			continue
		}
		if v.Kind != yaml.ScalarNode || v.Anchor != "" || k.Line != v.Line || k.Line == first.Line && key == "disabled" {
			return errPresetSource
		}
		line := k.Line - 1
		lines[line] = ""
		if value != "" {
			lines[line] = field
		}
		for j := line + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) != "" && !strings.HasPrefix(lines[j], strings.Repeat(" ", k.Column)) {
				break
			}
			lines[j] = ""
		}
		return nil
	}
	if value != "" {
		// A sequence's initial "- id: …" must stay first.
		if key == "disabled" {
			if len(node.Content) == 2 {
				lines[first.Line-1] += "\n" + field
				return nil
			}
			first = node.Content[2]
		}
		lines[first.Line-2] += "\n" + field
	}
	return nil
}

func composePreset(source string, draft *PresetDraft) (PresetTemplate, string, error) {
	var blank PresetTemplate
	// A row named "compaction-basic" is followed by the next YAML key,
	// not by an HTTP Basic credential.
	for line := range strings.SplitSeq(source, "\n") {
		if privacy.Sensitive(line) {
			return blank, "", errPresetPrivate
		}
	}
	root, err := presetYAML(source)
	if err != nil {
		return blank, "", err
	}
	lines := presetLines(strings.Split(source, "\n"))
	template := PresetTemplate{Rows: []PresetSwitch{}}
	for _, row := range root.Content {
		module := presetString(presetField(row, "name"))
		if module == "" || row.Style&yaml.FlowStyle != 0 {
			continue
		}
		config := presetField(row, "config")
		if module == presetPersona {
			if config == nil || config.Kind != yaml.MappingNode || config.Style&yaml.FlowStyle != 0 || len(config.Content) == 0 {
				continue
			}
			prefix := presetField(config, "prefix")
			complete := presetField(config, "complete")
			if !literalPresetValue(prefix, "!!str") || !literalPresetValue(complete, "!!bool") {
				continue
			}
			if template.HasPersona {
				return blank, "", errPresetSource
			}
			template.HasPersona = true
			template.Prompt = presetString(prefix)
			template.Complete = presetTrue(complete)
			if privacy.Sensitive(template.Prompt) {
				return blank, "", errPresetPrivate
			}
			if draft != nil {
				if draft.Prompt != template.Prompt || prefix == nil && draft.Complete != template.Complete {
					if err := lines.replace(config, "prefix", presetQuote(draft.Prompt)); err != nil {
						return blank, "", err
					}
				}
				if draft.Complete != template.Complete {
					value := ""
					if draft.Complete {
						value = "true"
					}
					if err := lines.replace(config, "complete", value); err != nil {
						return blank, "", err
					}
				}
			}
			continue
		}
		id := presetString(presetField(row, "id"))
		if id == "" {
			id = module
		}
		disabled := presetField(row, "disabled")
		if !literalPresetValue(disabled, "!!bool") {
			if !literalPresetValue(disabled, "!!js") || strings.Contains(strings.ReplaceAll(disabled.Value, " ", ""), "!=='win32'") {
				continue
			}
		}
		if privacy.UnsafeLabel(id) || privacy.UnsafeLabel(module) {
			return blank, "", errPresetSource
		}
		enabled := !presetTrue(disabled)
		i := len(template.Rows)
		template.Rows = append(template.Rows, PresetSwitch{id, module, presetKind(id, module, config), enabled})
		if draft != nil && i < len(draft.Enabled) && draft.Enabled[i] != enabled {
			value := "true"
			if draft.Enabled[i] {
				value = ""
			}
			if err := lines.replace(row, "disabled", value); err != nil {
				return blank, "", err
			}
		}
	}
	if draft != nil && (len(draft.Enabled) != len(template.Rows) || !template.HasPersona && (draft.Prompt != "" || draft.Complete)) {
		return blank, "", errPresetInvalid
	}
	return template, strings.Join(lines, "\n"), nil
}
