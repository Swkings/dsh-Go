package tavern

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

type worldDirectives struct {
	force, block, keep, once, outside bool
	additional                        [][]string
	exclude                           []string
}

// The header is declarative. Unknown directives allow a subsequent @@@
// fallback. No part of a book is ever evaluated as script.
func (e *worldItem) parseDirectives(in *worldInput) {
	if !strings.HasPrefix(e.Content, "@@") {
		return
	}
	d := &e.directives
	seen := map[string]bool{}
	fallback := false
	for strings.HasPrefix(e.Content, "@@") {
		line := e.Content
		e.Content = ""
		if i := strings.IndexAny(line, "\r\n"); i >= 0 {
			e.Content = line[i+1:]
			if line[i] == '\r' {
				e.Content = strings.TrimPrefix(e.Content, "\n")
			}
			line = line[:i]
		}
		if strings.HasPrefix(line, "@@@") {
			if !fallback {
				continue
			}
			line = line[1:]
		}
		name, value, _ := strings.Cut(strings.ReplaceAll(line[2:], "\t", " "), " ")
		value = trimWorldSpace(value)
		fallback = true
		if seen[name] && name != "additional_keys" {
			continue
		}
		switch name {
		case "activate", "dont_activate", "keep_activate_after_match", "dont_activate_after_match", "ignore_on_max_context":
			if value != "" {
				continue
			}
			switch name {
			case "activate":
				d.force = true
			case "dont_activate":
				d.block = true
			case "keep_activate_after_match":
				d.keep = true
			case "dont_activate_after_match":
				d.once = true
			}
		case "activate_only_after", "activate_only_every", "scan_depth", "depth", "reverse_depth", "is_greeting":
			n, err := strconv.ParseFloat(value, 64)
			if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
				continue
			}
			switch name {
			case "activate_only_after":
				d.outside = d.outside || float64(in.AssistantCount) < n
			case "activate_only_every":
				if n <= 0 {
					continue
				}
				d.outside = d.outside || math.Mod(float64(in.AssistantCount), n) != 0
			case "is_greeting":
				if in.Metadata.Greeting == nil || n < 0 || math.Trunc(n) != n {
					continue
				}
				d.outside = d.outside || float64(*in.Metadata.Greeting) != n
			case "scan_depth":
				depth := int(n)
				e.ScanDepth = &depth
			case "depth", "reverse_depth":
				if seen["position"] || name == "reverse_depth" && seen["depth"] {
					continue
				}
				if name == "reverse_depth" {
					n = float64(len(in.Messages)) - n
				}
				e.Position, e.Depth = 4, max(0, min(int(n), len(in.Messages)))
			}
		case "role":
			role := slices.Index([]string{"system", "user", "assistant"}, value)
			if role < 0 {
				continue
			}
			e.Role = role
		case "position":
			pos := slices.Index([]string{"before_desc", "after_desc"}, value)
			if pos < 0 {
				continue
			}
			e.Position = pos
		case "additional_keys", "exclude_keys":
			keys := strings.Split(value, ",")
			for i := range keys {
				keys[i] = trimWorldSpace(keys[i])
			}
			if slices.Contains(keys, "") || name == "exclude_keys" && e.UseRegex {
				continue
			}
			if name == "additional_keys" {
				d.additional = append(d.additional, keys)
			} else {
				d.exclude = keys
			}
		default:
			continue
		}
		seen[name] = true
		fallback = false
	}
	e.Content = strings.TrimLeft(e.Content, "\r\n")
}

func (e *worldItem) pattern(key string) (*regexp.Regexp, error) {
	if e.UseRegex {
		if !e.caseSensitive {
			key = "(?i)" + key
		}
		return regexp.Compile(key)
	}
	cut := strings.LastIndexByte(key, '/')
	if cut <= 0 || key[0] != '/' {
		return nil, nil
	}
	pattern, flags := key[1:cut], key[cut+1:]
	for i, r := range flags {
		if !strings.ContainsRune("gimsuy", r) || strings.ContainsRune(flags[:i], r) {
			return nil, nil
		}
		if strings.ContainsRune("ims", r) {
			pattern = "(?" + string(r) + ")" + pattern
		}
	}
	if strings.Contains(flags, "y") {
		pattern = "\\A(?:" + pattern + ")"
	}
	re, _ := regexp.Compile(pattern)
	return re, nil
}

func (e *worldItem) match(key, text string) bool {
	if re, err := e.pattern(key); err != nil {
		return false
	} else if re != nil {
		return re.MatchString(text)
	}
	if !e.caseSensitive {
		key = strings.ToLower(key)
		text = strings.ToLower(text)
	}
	if e.wholeWords && strings.IndexFunc(key, unicode.IsSpace) < 0 {
		re, err := regexp.Compile(`(?:^|\W)` + regexp.QuoteMeta(key) + `(?:$|\W)`)
		return err == nil && re.MatchString(text)
	}
	return strings.Contains(text, key)
}

func (e *worldItem) score(text string) int {
	if len(e.Key) == 0 {
		return 0
	}
	count := func(keys []string) int {
		n := 0
		for _, key := range keys {
			if e.match(key, text) {
				n++
			}
		}
		return n
	}
	n := count(e.Key)
	logic := e.raw.values["selectiveLogic"]
	if logic != nil && string(logic) != "null" {
		secondary := count(e.KeySecondary)
		if e.SelectiveLogic == 0 || e.SelectiveLogic == 3 && secondary == len(e.KeySecondary) {
			n += secondary
		}
	}
	return n
}

func (s *worldScan) matches(e *worldItem, timers *worldTimers) bool {
	if e.failed || e.Disable || e.delayed || len(e.Triggers) > 0 && !slices.Contains(e.Triggers, s.Trigger) {
		return false
	}
	f := e.CharacterFilter
	if len(f.Names) > 0 && slices.Contains(f.Names, s.CharacterName) == f.IsExclude {
		return false
	}
	if len(f.Tags) > 0 && s.CharacterTags != nil && slices.ContainsFunc(s.CharacterTags, func(v string) bool { return slices.Contains(f.Tags, v) }) == f.IsExclude {
		return false
	}
	if !e.sticky && (e.cooldown || e.level != 0 && (s.phase != recursion || e.level > s.level) || s.phase == recursion && s.Settings.Recursive && e.ExcludeRecursion) {
		return false
	}
	d := e.directives
	if d.force {
		return true
	}
	_, previous := timers.previous(e)
	if d.block || d.once && previous > 1 {
		return false
	}
	if d.keep && previous > 1 {
		return true
	}
	if d.outside {
		return false
	}
	text := s.text(e)
	match := func(key string) bool {
		x := s.expand(key)
		return x != "" && e.match(trimWorldSpace(x), text)
	}
	// V3 requires all primary regexes to be valid, even if the first matched.
	validMatch := func(keys []string) bool {
		if !e.UseRegex {
			return slices.ContainsFunc(keys, match)
		}
		found := false
		for _, key := range keys {
			re, err := e.pattern(s.expand(key))
			if err != nil {
				return false
			}
			found = found || re.MatchString(text)
		}
		return found
	}
	for _, keys := range d.additional {
		if !validMatch(keys) {
			return false
		}
	}
	if slices.ContainsFunc(d.exclude, match) {
		return false
	}
	if e.UseRegex {
		if !e.sticky && !e.external {
			return validMatch(e.Key)
		}
		for _, key := range e.Key {
			if _, err := e.pattern(s.expand(key)); err != nil {
				return false
			}
		}
		return true
	}
	if e.Constant || e.sticky || e.external {
		return true
	}
	if !validMatch(e.Key) {
		return false
	}
	if !e.Selective || len(e.KeySecondary) == 0 {
		return true
	}
	any, all := false, true
	for _, key := range e.KeySecondary {
		found := match(key)
		if e.SelectiveLogic == 0 && found || e.SelectiveLogic == 1 && !found {
			return true
		}
		any, all = any || found, all && found
	}
	return e.SelectiveLogic == 2 && !any || e.SelectiveLogic == 3 && all
}
