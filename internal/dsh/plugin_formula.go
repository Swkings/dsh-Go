// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_formula.dart (plugin profile). See THIRD_PARTY_NOTICES.md.

package dsh

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

const pluginDecimal = `(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?`

var (
	pluginToken  = regexp.MustCompile(`^(?:` + pluginDecimal + `|data(?:\.[a-zA-Z_]\w*|\[[0-9]{1,6}\])+|[a-zA-Z]+|[-+*/%(),])`)
	pluginNumber = regexp.MustCompile(`^[+-]?` + pluginDecimal + `$`)
)

type pluginMath struct {
	tokens []string
	data   any
}

// Evaluate within the projection so a binding's operands never cross the
// bridge. The plugin SDK deliberately has a smaller language than live chat.
func pluginFormula(source string, data any) (float64, bool) {
	if len(source) > 256 {
		return 0, false
	}
	p := pluginMath{data: data}
	for rest := strings.TrimLeft(source, " \t\r\n"); rest != ""; {
		token := pluginToken.FindString(rest)
		if token == "" || len(p.tokens) == 128 {
			return 0, false
		}
		p.tokens = append(p.tokens, token)
		rest = strings.TrimLeft(rest[len(token):], " \t\r\n")
	}
	value := p.sum(1)
	if len(p.tokens) != 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

func (p *pluginMath) take(token string) bool {
	if len(p.tokens) == 0 || p.tokens[0] != token {
		return false
	}
	p.tokens = p.tokens[1:]
	return true
}

// Invalid subexpressions propagate as NaN. Reject overflow immediately:
// 1/(1/0) and min(1, 1e308*2) must not turn back into valid numbers.
func (p *pluginMath) sum(depth int) float64 {
	value := p.term(depth)
	for {
		switch {
		case p.take("+"):
			value += p.term(depth)
		case p.take("-"):
			value -= p.term(depth)
		default:
			return value
		}
		if math.IsInf(value, 0) {
			return math.NaN()
		}
	}
}

func (p *pluginMath) term(depth int) float64 {
	value := p.factor(depth + 1)
	for {
		switch {
		case p.take("*"):
			value *= p.factor(depth + 1)
		case p.take("/"):
			value /= p.factor(depth + 1)
		case p.take("%"):
			divisor := math.Abs(p.factor(depth + 1))
			value = math.Mod(value, divisor)
			if value < 0 {
				value += divisor
			}
		default:
			return value
		}
		if math.IsInf(value, 0) {
			return math.NaN()
		}
	}
}

func (p *pluginMath) factor(depth int) float64 {
	if depth > 16 || len(p.tokens) == 0 {
		return math.NaN()
	}
	word := p.tokens[0]
	p.tokens = p.tokens[1:]
	switch word {
	case "+":
		return p.factor(depth + 1)
	case "-":
		return -p.factor(depth + 1)
	case "(":
		value := p.sum(depth + 1)
		if p.take(")") {
			return value
		}
	case "abs", "min", "max", "clamp":
		if !p.take("(") {
			return math.NaN()
		}
		first := p.sum(depth + 1)
		if word == "abs" && p.take(")") {
			return math.Abs(first)
		}
		if !p.take(",") {
			return math.NaN()
		}
		second := p.sum(depth + 1)
		switch {
		case word == "min" && p.take(")"):
			return math.Min(first, second)
		case word == "max" && p.take(")"):
			return math.Max(first, second)
		case word == "clamp" && p.take(","):
			third := p.sum(depth + 1)
			if second <= third && p.take(")") {
				return math.Max(second, math.Min(first, third))
			}
		}
	default:
		if strings.HasPrefix(word, "data.") || strings.HasPrefix(word, "data[") {
			if privatePluginPath(word) {
				return math.NaN()
			}
			switch n := pluginBinding(p.data, word).(type) {
			case float64:
				if !math.IsInf(n, 0) {
					return n
				}
				return math.NaN()
			case int:
				return float64(n)
			case string:
				word = strings.TrimSpace(n)
			default:
				return math.NaN()
			}
		}
		if pluginNumber.MatchString(word) {
			if n, err := strconv.ParseFloat(word, 64); err == nil {
				return n
			}
		}
	}
	return math.NaN()
}
