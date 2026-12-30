package tavern

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

type ScriptCatalog struct {
	Scripts []Script      `json:"scripts"`
	Issues  []ScriptIssue `json:"issues"`
}

type Script struct {
	Source         string         `json:"source"`
	AssetID        string         `json:"assetId"`
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Content        string         `json:"content"`
	Info           string         `json:"info"`
	ButtonsEnabled bool           `json:"buttonsEnabled"`
	Buttons        []ScriptButton `json:"buttons"`
	Digest         string         `json:"digest"`
	ReplyAvailable bool           `json:"replyAvailable,omitempty"`
	SentAvailable  bool           `json:"sentAvailable,omitempty"`
	characterName  string
}

type ScriptButton struct {
	Name    string `json:"name"`
	Visible bool   `json:"visible"`
}

type ScriptIssue struct {
	Source string `json:"source"`
	Path   string `json:"path"`
	Code   string `json:"code"`
}

// An explicit modern empty array suppresses the old field.
func extensionScripts(data scriptRow) any {
	extensions, _ := data["extensions"].(scriptRow)
	helper, _ := extensions["tavern_helper"].(scriptRow)
	if rows := helper["scripts"]; rows != nil {
		return rows
	}
	return extensions["TavernHelper_scripts"]
}

// Embedded helper trees are permissive. Even a disabled duplicate makes
// ownership ambiguous inside its source, but not in another source.
func (out *ScriptCatalog) collect(raw any, source, asset string) {
	if raw == nil {
		return
	}
	rows, ok := raw.([]any)
	if !ok {
		out.Issues = append(out.Issues, ScriptIssue{source, "$", "shapeMismatch"})
		return
	}
	type leaf struct {
		row      scriptRow
		path, id string
	}
	var leaves []leaf
	counts := map[string]int{}
	var walk func([]any, string, bool)
	walk = func(rows []any, path string, enabled bool) {
		for i, v := range rows {
			row, ok := v.(scriptRow)
			if !ok {
				continue
			}
			at := fmt.Sprintf("%s[%d]", path, i)
			key, children := scriptChildren(row)
			if row["type"] == "folder" || row["type"] != "script" && children != nil {
				walk(children, at+"."+key, enabled && row["enabled"] != false)
				continue
			}
			id, _ := row["id"].(string)
			counts[id]++
			content, _ := row["content"].(string)
			if enabled && row["enabled"] == true && trimWorldSpace(content) != "" {
				leaves = append(leaves, leaf{row, at, id})
			}
		}
	}
	walk(rows, "$", true)
	for _, item := range leaves {
		if item.id == "" || counts[item.id] != 1 {
			code := "ambiguousName"
			if item.id == "" {
				code = "missingScriptId"
			}
			out.Issues = append(out.Issues, ScriptIssue{source, item.path + ".id", code})
			continue
		}
		row := item.row
		button, _ := row["button"].(scriptRow)
		s := Script{
			Source: source, AssetID: asset, ID: item.id, Content: row["content"].(string),
			ButtonsEnabled: button["enabled"] != false, Buttons: []ScriptButton{},
		}
		s.Name, _ = row["name"].(string)
		s.Info, _ = row["info"].(string)
		buttons, _ := button["buttons"].([]any)
		for _, b := range buttons {
			button, _ := b.(scriptRow)
			if name, ok := button["name"].(string); ok {
				s.Buttons = append(s.Buttons, ScriptButton{name, button["visible"] != false})
			}
		}
		out.Scripts = append(out.Scripts, s)
	}
}

func (l *Library) ChatScripts(cardID, id, characterID string) (ScriptCatalog, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	path, err := l.path(cardID, id)
	if err != nil {
		return ScriptCatalog{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return ScriptCatalog{}, err
	}
	catalog, err := l.chatScripts(cardID, id, characterID, t)
	if r := l.scriptOffer; r != nil && !r.claimed && r.card == cardID && r.chat == id {
		for i, s := range catalog.Scripts {
			if r.candidates[s.Digest] != 0 {
				catalog.Scripts[i].ReplyAvailable = r.reply != ""
				catalog.Scripts[i].SentAvailable = r.sent != ""
			}
		}
	}
	return catalog, err
}

func (l *Library) chatScripts(cardID, id, characterID string, t tree) (ScriptCatalog, error) {
	lib, err := l.readScripts()
	if err != nil {
		return ScriptCatalog{}, err
	}
	out := ScriptCatalog{Scripts: []Script{}, Issues: []ScriptIssue{}}
	out.collect(lib.rows(), "global", "")
	presetID := t[0].prompts().PresetID
	preset, err := l.readPreset(presetID)
	if err != nil {
		return ScriptCatalog{}, err
	}
	if preset != nil && preset.Scripts != nil {
		for _, s := range preset.Scripts.Scripts {
			s.AssetID = presetID
			out.Scripts = append(out.Scripts, s)
		}
		out.Issues = append(out.Issues, preset.Scripts.Issues...)
	}
	var characterName string
	if characterID == "" && t[0].Group == nil {
		characterID = cardID
	}
	if characterID != "" {
		dir, err := l.directory(characterID)
		if err != nil {
			return ScriptCatalog{}, err
		}
		raw, err := l.currentCard(dir)
		if err != nil {
			return ScriptCatalog{}, err
		}
		var data scriptRow
		if json.Unmarshal(raw, &data) != nil || data == nil {
			return ScriptCatalog{}, errCard
		}
		if data["spec"] == "chara_card_v2" || data["spec"] == "chara_card_v3" {
			data, _ = data["data"].(scriptRow)
			if data == nil {
				return ScriptCatalog{}, errCard
			}
		}
		if t[0].Group == nil && characterID == cardID {
			characterName, _ = data["name"].(string)
		}
		out.collect(extensionScripts(data), "character", characterID)
	}
	if len(out.Scripts) == 0 {
		return out, nil
	}
	profile := t[0].Regex
	if profile == nil {
		dir, err := l.directory(cardID)
		if err != nil {
			return ScriptCatalog{}, err
		}
		var card macroCard
		if err = card.readProfile(dir); err != nil {
			return ScriptCatalog{}, err
		}
		profile = &card.profile
	}
	// Bind one user-reviewed action to the exact owner, text, controls and
	// branch snapshot. A changed selection requires a fresh review.
	branch := sha256.Sum256(encoded(t))
	available := out.Scripts[:0]
	for _, s := range out.Scripts {
		if !profile.External && nativeSPresetLoader(s.Content) {
			out.Issues = append(out.Issues, ScriptIssue{s.Source, s.ID, "nativeRuntimeSkipped"})
			continue
		}
		s.characterName = characterName
		s.Digest = s.digest(cardID, id, branch)
		available = append(available, s)
	}
	out.Scripts = available
	return out, nil
}

func (s Script) digest(cardID, id string, branch [32]byte) string {
	s.Digest = ""
	// Unlike persona selection, a card rename does not change the chat tree.
	return fmt.Sprintf("%x", sha256.Sum256(encoded([]any{cardID, id, branch, s, s.characterName})))
}

// Match only the complete SPreset bootstrap recognized by the Dart runtime.
// Never classify an unrelated script by name, size or a quoted loader URL.
func nativeSPresetLoader(source string) bool {
	if !strings.Contains(source, "/regex_bind/inject.js") {
		return false
	}
	var canonical strings.Builder
	for len(source) > 0 {
		switch {
		case strings.HasPrefix(source, "//"):
			_, source, _ = strings.Cut(source, "\n")
		case strings.HasPrefix(source, "/*"):
			_, rest, ok := strings.Cut(source[2:], "*/")
			if !ok {
				return false
			}
			source = rest
		case source[0] == '\'' || source[0] == '"':
			literal, rest, ok := strings.Cut(source[1:], source[:1])
			if !ok || strings.Contains(literal, "\\") {
				return false
			}
			if literal == "https://starowo.github.io/regex_bind/inject.js" {
				literal = "https://jnai2d9kgnbs6xzx5c.com/regex_bind/inject.js"
			}
			canonical.WriteString("\"" + literal + "\"")
			source = rest
		case source[0] == '`':
			return false
		default:
			r, size := utf8.DecodeRuneInString(source)
			if trimWorldSpace(source[:size]) != "" {
				canonical.WriteRune(r)
			}
			source = source[size:]
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(canonical.String()))) == "a80916e82f38145aa2e14846ed85d2d167598eb1c5104a576d681ad3bd8afc43"
}
