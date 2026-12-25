package workshop

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"regexp"
	"slices"
	"strings"
)

var assetName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$")
var hexColor = regexp.MustCompile("^#[0-9a-fA-F]{6}([0-9a-fA-F]{2})?$")
var colors = strings.Fields(`backdropTop backdropBottom glowPrimary glowSecondary surface onSurface onSurfaceVariant outline outlineVariant primary onPrimary primaryContainer onPrimaryContainer userBubble onUserBubble assistantBubble onAssistantBubble codeWellBg codeWellHeader codeWellFg codeWellBorder link heading rule userBubbleBorder assistantBorder composerFill composerBorder sendButton onSendButton inlineCodeBg inlineCodeFg patternInk cardFill chromeFill sheetFill hairline textTertiary success warning danger info syntaxKeyword syntaxString syntaxNumber syntaxComment syntaxFunction syntaxType`)

type rule func(any) bool

func choice(names string) rule {
	values := strings.Fields(names)
	return func(v any) bool { return slices.Contains(values, str(v)) }
}
func between(a, b float64) rule {
	return func(v any) bool { n, ok := v.(float64); return ok && a <= n && n <= b }
}
func boolean(v any) bool { _, ok := v.(bool); return ok }
func localized(limit int) rule {
	return func(v any) bool {
		m := obj(v)
		if len(m) == 0 {
			return false
		}
		for k, s := range m {
			if k != "zh" && k != "en" || !text(str(s), limit) {
				return false
			}
		}
		return true
	}
}
func colorTokens(v any) bool {
	if obj(v) == nil {
		return false
	}
	for k, x := range obj(v) {
		if !slices.Contains(colors, k) || x != nil && !hexColor.MatchString(str(x)) {
			return false
		}
	}
	return true
}

func merge(base, over object) object {
	m := object{}
	for k, v := range base {
		m[k] = v
	}
	for k, v := range over {
		if v == nil {
			delete(m, k)
			continue
		}
		if obj(v) != nil && obj(base[k]) != nil && obj(v)["zh"] == nil && obj(v)["en"] == nil {
			v = merge(obj(base[k]), obj(v))
		}
		m[k] = v
	}
	return m
}

func (p *pack) theme(read reader) error {
	m := p.manifest
	if !validID(str(m["id"])) || !text(str(m["name"]), 120) || m["source"] != nil && !validSource(str(m["source"])) {
		return badPack
	}
	if m["extends"] != nil {
		var presets []object
		_ = json.Unmarshal(themeJSON, &presets)
		idx := slices.IndexFunc(presets, func(x object) bool { return x["id"] == m["extends"] })
		if idx < 0 {
			return badPack
		}
		base := object{}
		for _, k := range strings.Fields("palette surfaces typography shapes components emptyState") {
			if presets[idx][k] != nil {
				base[k] = presets[idx][k]
			}
		}
		delete(m, "extends")
		m = merge(base, m)
		p.manifest = m
	}
	for k, n := range map[string]int{"author": 256, "description": 512, "license": 100} {
		if m[k] != nil && !text(str(m[k]), n) {
			return badPack
		}
	}
	if m["title"] != nil && !localized(120)(m["title"]) || m["tags"] != nil && list(m["tags"]) == nil {
		return badPack
	}
	budget := 32 << 20
	asset := func(name string, font bool) bool {
		if !assetName.MatchString(name) || strings.Contains(name, "..") || read == nil {
			return false
		}
		n := strings.ToLower(name)
		if font != (strings.HasSuffix(n, ".ttf") || strings.HasSuffix(n, ".otf")) {
			return false
		}
		if _, ok := p.assets[name]; ok {
			return true
		}
		limit := 8 << 20
		if font {
			limit = 16 << 20
		}
		b, err := read(name, min(budget, limit))
		if err != nil || len(b) == 0 {
			return false
		}
		switch {
		case font:
			if len(b) < 12 || !slices.Contains([]string{"OTTO", "true", "\x00\x01\x00\x00"}, string(b[:4])) {
				return false
			}
		case strings.HasSuffix(n, ".png"):
			if _, err = decodePNG(b, 4096); err != nil {
				return false
			}
		case strings.HasSuffix(n, ".webp"), strings.HasSuffix(n, ".gif"):
			if !canvas(n, b) {
				return false
			}
		default:
			return false
		}
		budget -= len(b)
		p.assets[name] = b
		return true
	}
	image := func(v any) bool { return asset(str(v), false) }
	font := func(v any) bool { return choice("system serif mono JetBrainsMono monospace")(v) || asset(str(v), true) }
	hex := func(v any) bool { return hexColor.MatchString(str(v)) }
	unit := between(0, 1)
	blur := between(0, 40)
	radius := between(0, 36)
	sections := map[string]map[string]rule{
		"palette": {
			"seed": hex, "seedDark": hex, "tintHue": between(0, 360), "tintChroma": between(0, 2), "glowOpacity": unit, "light": colorTokens, "dark": colorTokens,
		},
		"surfaces": {
			"preset": choice("glass paper flat outlined elevated"), "chromeBlur": blur, "sheetBlur": blur, "cardOpacity": unit, "pillOpacity": unit,
			"hairlineWidth": between(0, 3), "rimOpacity": unit, "shadowOpacity": unit, "backdropImage": image, "backdropOpacity": unit,
			"backdropRepeat": boolean, "backdropAnimate": boolean, "backdropBlur": blur, "backdropAlign": choice("center top bottom"),
			"pattern": choice("none dots grid lines diagonal grain cross waves"), "patternOpacity": unit, "patternScale": between(.5, 3),
			"glowLayout": choice("corners top bottom center"), "backdropGradient": choice("vertical diagonal horizontal radial"),
		},
		"typography": {
			"uiFont": font, "readingFont": font, "headingFont": font, "codeFont": font, "readingScale": between(.85, 1.25), "readingLineHeight": between(1.2, 2),
			"headingScale": between(.85, 1.35), "readingLetterSpacing": between(-.5, 2), "headingLetterSpacing": between(-1, 4),
			"headingWeight": func(v any) bool { return between(300, 900)(v) && math.Mod(num(v), 100) == 0 }, "codeScale": between(.85, 1.2),
		},
		"shapes": {
			"cornerScale": between(0, 1.6), "borderWidth": between(0, 2.5), "turnGap": between(12, 40), "inTurnGap": between(4, 20), "gutter": between(10, 28),
			"cornerStyle": choice("squircle round bevel"), "bubbleCorners": choice("uniform tail leaf"), "bubbleRadius": radius, "cardRadius": radius,
			"codeRadius": radius, "composerRadius": radius, "bubblePadH": between(10, 24), "bubblePadV": between(6, 16), "bubbleMaxWidth": between(.65, .92),
		},
		"components": {
			"headerStyle": choice("glass ghost outlined minimal"), "composerStyle": choice("floatingGlass solidPaper outlined"),
			"sendButtonStyle": choice("primary ink tonal outlined"), "userBubbleStyle": choice("soft outlined accent minimal gradient"),
			"assistantStyle": choice("plain card leftRule quote glass"), "useReadingFontForReply": boolean, "suggestionCardStyle": choice("glass paper outlined minimal"),
			"codeBlockStyle": choice("well outlined card"), "sendButtonShape": choice("circle squircle square"), "codeHeaderStyle": choice("bar plain"),
			"turnDivider": choice("none hairline dashed dots fade"), "headingStyle": choice("plain accent underline marker"),
			"bulletStyle": choice("dot dash diamond arrow square"), "headerTitleFont": choice("ui heading code"),
			"userLabel": localized(16), "assistantLabel": localized(16), "composerHint": localized(30), "assistantAvatar": image, "userAvatar": image,
		},
		"emptyState": {
			"layout": choice("centered editorial compact"), "heroStyle": choice("whale badge customImage hidden glyph seal"),
			"heroImage": image, "useReadingFontForGreeting": boolean, "showConnectedSubtitle": boolean,
			"suggestionsDisplay": choice("expanded collapsible grid"), "heroGlyph": func(v any) bool { return text(str(v), 4) },
			"heroScale": between(.6, 2), "greeting": localized(40), "subtitle": localized(60),
		},
	}
	for k, v := range m {
		switch k {
		case "schema", "id", "name", "author", "description", "license", "source", "title", "tags":
			continue
		}
		section := sections[k]
		if section == nil || obj(v) == nil {
			return badPack
		}
		for field, item := range obj(v) {
			if check := section[field]; check == nil || !check(item) {
				return badPack
			}
		}
	}
	empty := obj(m["emptyState"])
	switch empty["heroStyle"] {
	case "customImage":
		if empty["heroImage"] == nil {
			return badPack
		}
	case "glyph", "seal":
		if empty["heroGlyph"] == nil {
			return badPack
		}
	}
	return nil
}

// The WebView decodes animated images. Bound both their logical screen and
// the first GIF frame before passing bytes to its decoder.
func canvas(name string, b []byte) bool {
	le := binary.LittleEndian
	u16 := func(i int) int { return int(le.Uint16(b[i:])) }
	u24 := func(i int) int { return u16(i) + int(b[i+2])<<16 }
	w, h := 0, 0
	if strings.HasSuffix(name, ".gif") {
		if len(b) < 13 || string(b[:6]) != "GIF87a" && string(b[:6]) != "GIF89a" {
			return false
		}
		at := 13
		if b[10]&128 != 0 {
			at += 6 << (b[10] & 7)
		}
		for at+9 < len(b) {
			if b[at] == 44 {
				w = max(u16(6), u16(at+1)+u16(at+5))
				h = max(u16(8), u16(at+3)+u16(at+7))
				break
			}
			if b[at] != 33 {
				return false
			}
			at += 2
			for at < len(b) && b[at] != 0 {
				at += int(b[at]) + 1
			}
			at++
		}
	} else {
		if len(b) < 25 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
			return false
		}
		switch string(b[12:16]) {
		case "VP8X":
			if len(b) >= 30 {
				w, h = u24(24)+1, u24(27)+1
			}
		case "VP8 ":
			if len(b) >= 30 {
				w, h = u16(26)&0x3fff, u16(28)&0x3fff
			}
		case "VP8L":
			bits := le.Uint32(b[21:])
			w, h = int(bits&0x3fff)+1, int(bits>>14&0x3fff)+1
		}
	}
	return w > 0 && h > 0 && w <= 4096 && h <= 4096 && w*h <= 4<<20
}
