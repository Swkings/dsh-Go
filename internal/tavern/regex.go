package tavern

import (
	"maps"
	"math"
	"slices"
	"strings"
)

// ST 1.19 and packages/dsh_tavern/lib/src/regex. Persist only the declarative
// fields. In particular an extension cannot select an evaluator or supply code.
type regexRule struct {
	Pattern, Replacement                                 string
	Trims                                                []string
	Placement                                            []int
	Disabled, Display, Prompt, Edit, Invalid, PresetCopy bool
	Substitute                                           int
	Min, Max                                             *float64
}

const (
	regexUser     = 1
	regexAI       = 2
	regexNarrator = 3
	regexWorld    = 5

	// The Dart display worker limits also bound expansion of untrusted captures
	// when preparing a prompt or storing a turn.
	regexInput        = 512 << 10
	regexOutput       = 2 << 20
	regexReplacements = 20000
	regexMaxRules     = 200
)

func regexRows(raw any) []regexRule {
	rows, _ := raw.([]any)
	var result []regexRule
	for _, item := range rows {
		v, ok := item.(map[string]any)
		if !ok {
			continue
		}
		pattern, p := v["findRegex"].(string)
		replacement, r := v["replaceString"].(string)
		rule := regexRule{Pattern: pattern, Replacement: replacement, Invalid: !p || !r,
			Display: presetTruthy(v["markdownOnly"]), Prompt: presetTruthy(v["promptOnly"]),
			Edit: presetTruthy(v["runOnEdit"]), Disabled: presetTruthy(v["disabled"]),
			PresetCopy: strings.HasPrefix(presetText(v["id"]), "preset_") || strings.HasPrefix(presetText(v["scriptName"]), "[s]") || presetTruthy(v["preset-regex"])}
		if x := worldNumber(v["substituteRegex"]); x == 1 || x == 2 {
			rule.Substitute = int(x)
		}
		for key, dst := range map[string]**float64{"minDepth": &rule.Min, "maxDepth": &rule.Max} {
			if x := worldNumber(v[key]); v[key] != nil && !math.IsNaN(x) && !math.IsInf(x, 0) {
				*dst = &x
			}
		}
		if v["trimStrings"] != nil {
			trims, ok := v["trimStrings"].([]any)
			if !ok {
				rule.Invalid = true
			}
			for _, val := range trims {
				s, ok := val.(string)
				if !ok {
					rule.Invalid = true
					break
				}
				rule.Trims = append(rule.Trims, s)
			}
		}
		placement, _ := v["placement"].([]any)
		if slices.Contains(placement, any(float64(0))) {
			rule.Prompt, rule.Display = true, true
			if len(placement) == 1 {
				rule.Placement = []int{1, 2, 3, 5, 6}
			}
			placement = slices.DeleteFunc(slices.Clone(placement), func(v any) bool { return v == float64(0) })
		}
		for _, n := range placement {
			switch n {
			case float64(4):
				if len(placement) == 1 {
					rule.Placement = append(rule.Placement, 3)
				}
			case float64(1), float64(2), float64(3), float64(5), float64(6):
				rule.Placement = append(rule.Placement, int(n.(float64)))
			}
		}
		result = append(result, rule)
	}
	return result
}

type regexPhase int

const (
	writeBack regexPhase = iota
	promptOnly
	displayOnly
)

type regexCall struct {
	phase     regexPhase
	placement int
	depth     *float64
	edit      bool
	speaker   string // Only trimStrings override {{char}}.
}

func (r regexRule) eligible(c regexCall) bool {
	if r.Disabled || c.edit && !r.Edit || !slices.Contains(r.Placement, c.placement) {
		return false
	}
	if c.phase == writeBack {
		return !r.Display && !r.Prompt
	}
	if c.depth != nil {
		d := *c.depth
		if r.Min != nil && *r.Min >= -1 && d < *r.Min || r.Max != nil && *r.Max >= 0 && d > *r.Max {
			return false
		}
	}
	return c.phase == promptOnly && r.Prompt || c.phase == displayOnly && r.Display
}

type regexProgram struct {
	regexRule
	compiled     *regexPattern
	all, skipped bool
}

type regexSet []regexProgram

func (s *regexSet) add(rows []regexRule, excludePreset bool) {
	for _, r := range rows {
		if r.Disabled || excludePreset && r.PresetCopy || len(r.Placement) == 0 || r.Pattern == "" && !r.Invalid {
			continue
		}
		if len(*s) >= regexMaxRules {
			// Do not compile surplus patterns before the worker's rule limit.
			*s = append(*s, regexProgram{skipped: true})
			continue
		}
		r.Replacement = matchMacro.ReplaceAllLiteralString(r.Replacement, "$0")
		p := regexProgram{regexRule: r, skipped: r.Invalid}
		if !r.Invalid && r.Substitute == 0 {
			p.compiled, p.all = compileRegex(r.Pattern)
			p.skipped = p.compiled == nil
		}
		*s = append(*s, p)
	}
}

func (s regexSet) skipped() int {
	count := 0
	for _, p := range s {
		if p.skipped {
			count++
		}
	}
	return count
}

type regexExpand func(text, override string, escape bool) string

func (m *macroContext) applyRegex(input string, c regexCall) string {
	return m.regex.apply(input, c, m.regexExpand, m)
}

func (s regexSet) apply(input string, c regexCall, expand regexExpand, owner *macroContext) string {
	remaining := regexReplacements
	for i := range s {
		rule := &s[i]
		if input == "" {
			break
		}
		if !rule.eligible(c) {
			continue
		}
		if rule.Invalid || len(input) > regexInput {
			rule.skipped = true
			continue
		}
		re, all := rule.compiled, rule.all
		if rule.Substitute > 0 {
			re, all = compileRegex(expand(rule.Pattern, "", rule.Substitute == 2))
		}
		if re == nil {
			rule.skipped = true
			continue
		}
		// A replacement rejected halfway through a large expansion must
		// not publish the writes performed by its earlier matches.
		var staged *macroContext
		render := expand
		if owner != nil {
			render = func(value, speaker string, escape bool) string {
				if staged == nil && strings.Contains(value, "{{") {
					copyOfOwner := *owner
					copyOfOwner.local, copyOfOwner.global = maps.Clone(owner.local), maps.Clone(owner.global)
					staged = &copyOfOwner
				}
				if staged != nil {
					return staged.regexExpand(value, speaker, escape)
				}
				return expand(value, speaker, escape)
			}
		}
		result, n, ok := rule.replace(input, re, all, remaining, c.speaker, render)
		if !ok {
			rule.skipped = true
			continue
		}
		if staged != nil {
			*owner = *staged
		}
		remaining -= n
		input = result
	}
	return input
}
