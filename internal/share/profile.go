package share

import (
	"bytes"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	MaxProfileFileBytes = maxFile
	profileLimit        = 1 << 20 // v1 limits the code and inflated body separately.
)

type Profile struct {
	settings []ProfileSetting
	Skipped  int
}

type ProfileSetting struct {
	Namespace string `json:"namespace"`
	Field     string `json:"field"`
	Value     any    `json:"value"`
}

func (p *Profile) Settings() []ProfileSetting { return slices.Clone(p.settings) }

var profileNamespace = regexp.MustCompile(`^[A-Za-z0-9._:@/-]{1,80}$`)

// Only these exact built-in fields have a portable, non-executable meaning.
// No generic strings, account settings, plugin definitions or credentials
// cross the preview boundary, even if a target plugin offers a permissive schema.
var profileEnums = map[string]map[string][]string{
	"ui-theme": {"preference": {"light", "dark", "system"}},
	"ui-chat": {
		"transcriptView":   {"compact", "standard", "detailed", "verbose", "normal", "expanded"},
		"collapseTiming":   {"completion", "next-input"},
		"foldedReplies":    {"all", "final"},
		"linkOpening":      {"sidebar", "new-tab"},
		"performanceUsage": {"compact", "detailed"},
	},
	"ui-conversation": {"busyEnter": {"queue", "steer"}},
	"locale":          {"preference": {"zh", "zh-CN", "zh-TW", "en", "en-US", "ja", "ja-JP", "ko", "ko-KR", "ru", "ru-RU", "es", "es-ES"}},
}

// Accepts also applies to a Host's existing value before showing the diff.
// The target must independently authorize each field and validate its bounds.
func (s ProfileSetting) Accepts(value any) bool {
	switch v := value.(type) {
	case string:
		return slices.Contains(profileEnums[s.Namespace][s.Field], v)
	case bool:
		return s.Namespace == "ui-sidebar-documentpreview" && s.Field == "newFilePreview"
	case float64:
		if v < 0 || v > 1<<53-1 || v != math.Trunc(v) {
			return false
		}
		switch s.Namespace {
		case "ui-theme":
			return s.Field == "fontSize" || s.Field == "codeFontSize" || s.Field == "terminalFontSize"
		case "ui-context-menu":
			return s.Field == "resolutionTimeoutMs"
		case "ui-workspace":
			return s.Field == "recentViewLimit"
		case "ui-conversation":
			return s.Field == "maxConcurrentFileUploads"
		case "shortcuts":
			return s.Field == "stopSequenceMs"
		}
	}
	return false
}

// DecodeProfile reads a v1 .dshgo envelope or bare inline code. Only the
// checksummed body determines its kind. Discard every non-settings section.
func DecodeProfile(data []byte) (*Profile, error) {
	if len(data) > MaxProfileFileBytes {
		return nil, tooLarge
	}
	if !utf8.Valid(data) {
		return nil, invalid
	}
	code := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	if strings.HasPrefix(code, "{") {
		header := asObject([]byte(code))
		if _, err := strconv.Atoi(string(header["dshgo"])); err != nil {
			return nil, invalid
		}
		code = strings.TrimSpace(text(header["code"]))
	}
	if len(code) > profileLimit {
		return nil, tooLarge
	}
	body, err := decodeCodeLimit(code, profileLimit)
	if err != nil {
		return nil, err
	}
	raw := asObject(body)
	if raw == nil {
		return nil, invalid
	}
	if text(raw["kind"]) != "profile" {
		return nil, wrongKind
	}
	v, err := strconv.Atoi(string(raw["v"]))
	if err != nil || v < 1 {
		return nil, invalid
	}
	if v > 1 {
		return nil, newer
	}
	p := new(Profile)
	// Respect the v1 envelope limits, without materializing plugin/skill
	// objects or forwarding any unreviewed strings from them.
	for k, maxItems := range map[string]int{"plugins": 64, "presets": 64, "skills": 32, "workshop": 32} {
		if value := raw[k]; value != nil {
			var entries []json.RawMessage
			if json.Unmarshal(value, &entries) != nil || len(entries) > maxItems {
				return nil, invalid
			}
			p.Skipped += len(entries)
		}
	}
	if value := raw["agentsMd"]; value != nil && !bytes.Equal(value, []byte("null")) {
		var s string
		if json.Unmarshal(value, &s) != nil || len(utf16.Encode([]rune(s))) > 64<<10 {
			return nil, invalid
		}
		if strings.TrimSpace(s) != "" {
			p.Skipped++
		}
	}
	var namespaces object
	if value := raw["settings"]; value != nil && json.Unmarshal(value, &namespaces) != nil {
		return nil, invalid
	}
	for ns, section := range namespaces {
		fields := asObject(section)
		if !profileNamespace.MatchString(ns) || fields == nil {
			return nil, invalid
		}
		for field, value := range fields {
			item := ProfileSetting{Namespace: ns, Field: field}
			// Keep nested plugin data opaque, including custom scripts.
			if value[0] == '{' || value[0] == '[' || json.Unmarshal(value, &item.Value) != nil || !item.Accepts(item.Value) {
				p.Skipped++
				continue
			}
			p.settings = append(p.settings, item)
		}
	}
	SortProfileSettings(p.settings)
	return p, nil
}

func SortProfileSettings(items []ProfileSetting) {
	slices.SortFunc(items, func(a, b ProfileSetting) int {
		if a.Namespace != b.Namespace {
			return strings.Compare(a.Namespace, b.Namespace)
		}
		return strings.Compare(a.Field, b.Field)
	})
}

// A v1 profile carries only portable user overrides, never the engine's
// schema, inherited values, host identity or unreviewed namespaces.
func ProfileCode(settings []ProfileSetting) (string, error) {
	if len(settings) == 0 {
		return "", review
	}
	sections := make(map[string]map[string]any)
	for _, item := range settings {
		if !item.Accepts(item.Value) {
			return "", review
		}
		fields := sections[item.Namespace]
		if fields == nil {
			fields = make(map[string]any)
			sections[item.Namespace] = fields
		}
		if _, ok := fields[item.Field]; ok {
			return "", review
		}
		fields[item.Field] = item.Value
	}
	body, err := json.Marshal(map[string]any{"v": 1, "kind": "profile", "created": time.Now().UTC().Format(time.RFC3339Nano), "settings": sections})
	if err != nil {
		return "", invalid
	}
	return encodeCode(body)
}

func EncodeProfile(settings []ProfileSetting) ([]byte, error) {
	code, err := ProfileCode(settings)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"dshgo": 1, "kind": "profile", "code": code})
}
