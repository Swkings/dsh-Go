package tavern

import (
	"regexp"
	"slices"
	"strings"
)

var (
	macroLegacyName = regexp.MustCompile(`(?i)<(USER|BOT|CHAR|GROUP|CHARIFNOTGROUP)>`)
	macroTimeAlias  = regexp.MustCompile(`(?i)\{\{time_(UTC[+-]\d+)\}\}`)
	macroTrim       = regexp.MustCompile(`(?i)(?:\r?\n)*\{\{trim\}\}(?:\r?\n)*`)
	macroName       = regexp.MustCompile(`^(?:[a-zA-Z][\w-]*|//)`)
	macroVarName    = regexp.MustCompile(`^[a-zA-Z](?:[\w-]*\w)?`)
	macroEscaped    = strings.NewReplacer(`\{`, "{", `\}`, "}")
)

type macroCall struct {
	start, end, close  int
	name               string
	scope              byte
	operator           string
	args               []string
	body               string
	closing, keep, raw bool
}

func prepareMacros(text string) string {
	text = macroTimeAlias.ReplaceAllString(text, "{{time::${1}}}")
	return macroLegacyName.ReplaceAllStringFunc(text, func(mark string) string {
		name := strings.ToLower(mark[1 : len(mark)-1])
		if name == "bot" {
			name = "char"
		}
		return "{{" + name + "}}"
	})
}

// Pair braces first so an incomplete outer call cannot hide a valid inner call.
// Values returned by a macro never become input tokens in the same pass.
func parseMacros(text string) []macroCall {
	var open []int
	var spans [][2]int
	for i := 0; i+1 < len(text); i++ {
		switch text[i : i+2] {
		case "{{":
			for i+2 < len(text) && text[i+2] == '{' {
				i++
			}
			open = append(open, i)
			i++
		case "}}":
			if len(open) == 0 {
				continue
			}
			start := open[len(open)-1]
			open = open[:len(open)-1]
			for len(spans) > 0 && spans[len(spans)-1][0] > start {
				spans = spans[:len(spans)-1]
			}
			spans = append(spans, [2]int{start, i + 2})
			i++
		}
	}
	calls := make([]macroCall, len(spans))
	var stacks map[string][]int
	for i, span := range spans {
		call := readMacro(text[span[0]+2 : span[1]-2])
		call.start, call.end = span[0], span[1]
		calls[i] = call
		if call.name == "" || call.scope != 0 {
			continue
		}
		if !call.closing {
			if stacks == nil {
				stacks = map[string][]int{}
			}
			stacks[call.name] = append(stacks[call.name], i)
			continue
		}
		stack := stacks[call.name]
		for len(stack) > 0 {
			j := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			begin := &calls[j]
			if !begin.acceptsBody() {
				if len(stack) == 0 {
					begin.raw = true
				}
				continue
			}
			begin.body = text[begin.end:call.start]
			begin.close = call.end
			break
		}
		if stacks != nil {
			stacks[call.name] = stack
		}
	}
	return calls
}

func readMacro(body string) macroCall {
	var c macroCall
	body = trimWorldSpace(body)
	for body != "" && !strings.HasPrefix(body, "//") && strings.ContainsRune("!?~#/>", rune(body[0])) {
		c.closing = c.closing || body[0] == '/'
		c.keep = c.keep || body[0] == '#'
		body = trimWorldSpace(body[1:])
	}
	if body != "" && (body[0] == '.' || body[0] == '$') {
		c.scope = body[0]
		body = trimWorldSpace(body[1:])
		c.name = macroVarName.FindString(body)
		if c.name == "" {
			return macroCall{raw: true}
		}
		rest := trimWorldSpace(body[len(c.name):])
		if rest == "" {
			return c
		}
		for _, op := range []string{"??=", "||=", "++", "--", "??", "||", "+=", "-=", "==", "!=", ">=", "<=", ">", "<", "="} {
			value, ok := strings.CutPrefix(rest, op)
			if !ok {
				continue
			}
			value = trimWorldSpace(value)
			if (op == "++" || op == "--") && value != "" {
				break
			}
			c.operator, c.args = op, []string{value}
			return c
		}
		return macroCall{raw: true}
	}
	name := macroName.FindString(body)
	if name == "" {
		return c
	}
	c.name = strings.ToLower(name)
	rest := body[len(name):]
	args := trimWorldSpace(rest)
	switch {
	case args == "":
		return c
	case strings.HasPrefix(args, "::"):
		args = args[2:]
		start, level := 0, 0
		for i := 0; i+1 < len(args); i++ {
			switch args[i : i+2] {
			case "{{":
				level++
				i++
			case "}}":
				level--
				i++
			case "::":
				if level == 0 {
					c.args = append(c.args, trimWorldSpace(args[start:i]))
					i++
					start = i + 1
				}
			}
		}
		c.args = append(c.args, trimWorldSpace(args[start:]))
	case args[0] == ':':
		c.args = []string{trimWorldSpace(args[1:])}
	case name == "//" || rest != args || args[0] == '|':
		c.args = []string{args}
		if name == "//" && args[0] == '/' {
			c.closing = true
		}
	default:
		c.name = ""
	}
	return c
}

func (c macroCall) acceptsBody() bool {
	if n := variableArity(c.name); n > 0 {
		return len(c.args) == n-1
	}
	switch c.name {
	case "if", "timediff":
		return len(c.args) == 1
	case "reverse", "trim", "comment", "//", "space", "newline", "datetimeformat", "outlet", "time", "roll", "greeting", "charfirstmessage", "banned":
		return len(c.args) == 0
	}
	return false
}

func trimMacroBody(text string) string {
	lines := strings.Split(text, "\n")
	indent := 0
	for _, line := range lines {
		if trimWorldSpace(line) != "" {
			indent = len(line) - len(strings.TrimLeft(line, " \t"))
			break
		}
	}
	if indent == 0 {
		return trimWorldSpace(text)
	}
	for i, line := range lines {
		n := len(line) - len(strings.TrimLeft(line, " \t"))
		lines[i] = line[min(n, indent):]
	}
	return trimWorldSpace(strings.Join(lines, "\n"))
}

func (m *macroEval) render(text string, depth, offset int) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	// Cards and lorebooks are external. Leave pathological nesting or an
	// oversized expansion literal rather than allocating from a user count.
	if depth > 128 {
		return text
	}
	var out strings.Builder
	cursor, previous := 0, 0
	for _, call := range parseMacros(text) {
		if call.start < cursor {
			continue
		}
		out.WriteString(text[cursor:call.start])
		cursor = max(call.end, call.close)
		offset += utf16Length(text[previous:call.start])
		previous = call.start
		if call.closing || call.raw {
			out.WriteString(text[call.start:cursor])
			continue
		}
		if call.scope != 0 {
			valueAt := offset
			if len(call.args) > 0 && strings.Contains(call.args[0], "{{") {
				prefix, _, _ := strings.Cut(text[call.start+2:call.end], call.args[0])
				valueAt += 2 + utf16Length(prefix)
			}
			out.WriteString(m.process(m.expression(call, depth+1, valueAt)))
		} else if call.name == "if" {
			if call.close > 0 {
				call.args = append(call.args, call.body)
			}
			if len(call.args) == 2 {
				out.WriteString(m.process(m.condition(call, depth+1, offset)))
			} else {
				out.WriteString(text[call.start:cursor])
			}
		} else {
			args := slices.Clone(call.args)
			size := 0
			raw, argOffset := text[call.start+2:call.end-2], offset+2
			for i, v := range args {
				if strings.Contains(v, "{{") {
					prefix, rest, _ := strings.Cut(raw, v)
					argOffset += utf16Length(prefix)
					args[i] = m.render(v, depth+1, argOffset)
					raw, argOffset = rest, argOffset+utf16Length(v)
				}
				size += len(args[i])
				if size > m.limit {
					return text
				}
			}
			if call.close > 0 {
				body := m.render(call.body, depth+1, offset+utf16Length(text[call.start:call.end]))
				if !call.keep {
					body = trimMacroBody(body)
				}
				args = append(args, body)
			}
			value, ok := m.resolve(call.name, args, call.close > 0, offset)
			if !ok {
				// Unknown calls and arity errors retain their original separators.
				inner := text[call.start+2 : call.end-2]
				var fallback strings.Builder
				fallback.WriteString("{{")
				for i, raw := range call.args {
					if strings.Contains(raw, "{{") {
						before, after, _ := strings.Cut(inner, raw)
						fallback.WriteString(before)
						fallback.WriteString(args[i])
						inner = after
					}
				}
				fallback.WriteString(inner)
				fallback.WriteString(text[call.end-2 : cursor])
				value = fallback.String()
			} else {
				value = m.process(value)
			}
			out.WriteString(value)
		}
		if out.Len() > m.limit {
			return text
		}
	}
	out.WriteString(text[cursor:])
	return out.String()
}

func (m *macroEval) process(value string) string {
	if m.escape {
		return escapeRegexValue(value)
	}
	return value
}

func (m *macroEval) condition(call macroCall, depth, offset int) string {
	test, body := call.args[0], call.args[1]
	invert := strings.HasPrefix(test, "!")
	if invert {
		test = trimWorldSpace(test[1:])
	}
	test = m.render(test, depth, offset)
	if len(test) > 1 && (test[0] == '.' || test[0] == '$') && macroVarName.FindString(test[1:]) == test[1:] {
		test = m.variables(test[0] == '$').get(test[1:])
	} else if value, ok := m.resolve(strings.ToLower(test), nil, false, offset); ok {
		test = value
	}
	yes := !macroFalse(test) != invert
	var selected string
	if yes {
		selected = body
	}
	skip := 0
	for _, item := range parseMacros(body) {
		if item.start < skip {
			continue
		}
		if item.name == "else" && item.scope == 0 && !item.closing {
			if yes {
				selected = body[:item.start]
			} else {
				selected = body[item.end:]
			}
			break
		}
		skip = item.close
	}
	value := m.render(selected, depth, offset)
	if call.keep {
		return value
	}
	return trimMacroBody(value)
}
