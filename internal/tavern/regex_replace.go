package tavern

import (
	"encoding/hex"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	matchMacro    = regexp.MustCompile(`(?i)\{\{match\}\}`)
	regexCapture  = regexp.MustCompile(`\$(\d+)|\$<([^>]+)>`)
	scriptLine    = regexp.MustCompile("[^\r\n\u2028\u2029]+")
	scriptLiteral = regexp.MustCompile(`^/(.+)/([A-Za-z]*)`)
	scriptEscape  = strings.NewReplacer("\n", `\n`, "\r", `\r`, "\t", `\t`, "\v", `\v`, "\f", `\f`, "\x00", `\0`, "/", `\/`)
)

func escapeRegexValue(value string) string {
	return scriptEscape.Replace(regexp.QuoteMeta(value))
}

// ST treats duplicate or unknown flags as part of the whole pattern. RE2
// rejects JS constructs such as backreferences and lookarounds without
// running them in an unbounded backtracking engine.
func compileRegex(text string) (*regexPattern, bool) {
	if len(text) > regexInput {
		return nil, false
	}
	pattern := scriptLine.FindString(text)
	if pattern == "" {
		return nil, false
	}
	flags := ""
	if parsed := scriptLiteral.FindStringSubmatch(pattern); parsed != nil {
		pattern, flags = parsed[1], parsed[2]
		for i, r := range flags {
			if !strings.ContainsRune("gmixXsuUAJ", r) || strings.ContainsRune(flags[:i], r) {
				pattern, flags = text, ""
				break
			}
		}
	}
	if strings.ContainsAny(flags, "xXUAJ") {
		return nil, false
	}
	units := !strings.Contains(flags, "u")
	if units {
		pattern = codeUnits(pattern)
	}
	var out strings.Builder
	for _, f := range flags {
		if strings.ContainsRune("ims", f) {
			out.WriteString("(?" + string(f) + ")")
		}
	}
	// ECMAScript excludes all four line separators from a plain dot.
	class := false
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		switch ch {
		case '\\':
			if i+1 < len(pattern) {
				i++
				if pattern[i] >= '1' && pattern[i] <= '9' {
					return nil, false
				}
				if strings.HasPrefix(pattern[i:], `p{Script=`) || strings.HasPrefix(pattern[i:], `P{Script=`) {
					out.WriteByte(ch)
					out.WriteByte(pattern[i])
					out.WriteByte('{')
					i += len("p{Script=") - 1
					continue
				}
				out.WriteByte(ch)
				ch = pattern[i]
			}
		case '(':
			if !class && strings.HasPrefix(pattern[i:], "(?<") {
				name, _, ok := strings.Cut(pattern[i+3:], ">")
				if !ok || !captureName.MatchString(name) {
					return nil, false
				}
				out.WriteString("(?<" + hex.EncodeToString([]byte(name)) + ">")
				i += len(name) + 3
				continue
			}
		case '[':
			class = true
		case ']':
			class = false
		case '.':
			if !class && !strings.Contains(flags, "s") {
				out.WriteString(`[^\r\n\x{2028}\x{2029}]`)
				continue
			}
		}
		out.WriteByte(ch)
	}
	re, err := regexp.Compile(out.String())
	if err != nil {
		return nil, false
	}
	return &regexPattern{re, units, strings.Contains(flags, "m") && !strings.Contains(pattern, `\r`)}, strings.Contains(flags, "g")
}

func (p *regexProgram) replace(text string, re *regexPattern, all bool, remaining int, override string, expand regexExpand) (string, int, bool) {
	// Bound the submatch index table before asking regexp to allocate it.
	capacity := min(remaining, regexOutput/(16*(1+re.NumSubexp())))
	if !all {
		capacity = min(capacity, 1)
	}
	original := text
	if re.units {
		text = codeUnits(text)
	}
	search := text
	if re.crlf {
		search = strings.ReplaceAll(text, "\r", "\n")
	}
	var matches [][]int
	if all {
		matches = re.FindAllStringSubmatchIndex(search, capacity+1)
		// FindAll drops an empty match immediately following a nonempty one.
		// Restore that occurrence for nullable patterns without context assertions.
		if len(matches) > 0 && len(matches) <= capacity && !strings.ContainsAny(re.String(), "^$") && !strings.Contains(re.String(), `\b`) && !strings.Contains(re.String(), `\B`) {
			if empty := re.FindStringSubmatchIndex(""); empty != nil {
				var full [][]int
				for i, v := range matches {
					full = append(full, v)
					if v[0] != v[1] && (i+1 == len(matches) || matches[i+1][0] > v[1]) {
						extra := slices.Clone(empty)
						for j, k := range extra {
							if k >= 0 {
								extra[j] += v[1]
							}
						}
						full = append(full, extra)
					}
				}
				matches = full
			}
		}
	} else if match := re.FindStringSubmatchIndex(search); match != nil {
		matches = [][]int{match}
	}
	if len(matches) > capacity {
		return "", 0, false
	}
	if len(matches) == 0 {
		return original, 0, true
	}
	var result strings.Builder
	pos, offset, last := 0, 0, 0
	for _, match := range matches {
		result.WriteString(text[pos:match[0]])
		if re.units {
			offset += utf8.RuneCountInString(text[last:match[0]])
		} else {
			offset += utf16Length(text[last:match[0]])
		}
		last = match[0]
		value, ok := p.template(text, re, match, offset, override, expand)
		if !ok {
			return "", 0, false
		}
		if re.units {
			decoded := joinUnits(value)
			if expanded := expand(decoded, "", false); expanded != decoded {
				value = codeUnits(expanded)
			}
		} else {
			value = expand(value, "", false)
		}
		if len(value) > regexOutput-result.Len() {
			return "", 0, false
		}
		result.WriteString(value)
		pos = match[1]
	}
	if len(text)-pos > regexOutput-result.Len() {
		return "", 0, false
	}
	result.WriteString(text[pos:])
	output := result.String()
	if re.units {
		output = joinUnits(output)
	}
	return output, len(matches), true
}

func (p *regexProgram) template(text string, re *regexPattern, match []int, offset int, override string, expand regexExpand) (string, bool) {
	value := p.Replacement
	if re.units {
		value = codeUnits(value)
	}
	if len(value) > regexOutput {
		return "", false
	}
	var b strings.Builder
	for {
		ref := regexCapture.FindStringSubmatchIndex(value)
		if ref == nil {
			break
		}
		b.WriteString(value[:ref[0]])
		var n int
		if ref[2] < 0 {
			n = re.SubexpIndex(hex.EncodeToString([]byte(value[ref[4]:ref[5]])))
		} else {
			index, err := strconv.Atoi(value[ref[2]:ref[3]])
			n = index
			if err != nil {
				n = -1
			}
		}
		value = value[ref[1]:]
		var captured string
		switch {
		case n < 0:
			continue
		case n <= re.NumSubexp():
			if match[2*n] >= 0 {
				captured = text[match[2*n]:match[2*n+1]]
			}
		case n == re.NumSubexp()+1:
			// ST indexes the actual callback arguments, including offset and input.
			if match[0] == 0 {
				continue
			}
			if len(p.Trims) != 0 {
				return "", false
			}
			captured = strconv.Itoa(offset)
		case n == re.NumSubexp()+2:
			captured = text
		case n == re.NumSubexp()+3:
			for _, name := range re.SubexpNames() {
				if name != "" {
					return "", false
				}
			}
		}
		if captured != "" {
			for _, trim := range p.Trims {
				remove := expand(trim, override, false)
				if re.units {
					remove = codeUnits(remove)
				}
				captured = strings.ReplaceAll(captured, remove, "")
			}
		}
		if len(captured) > regexOutput-b.Len() {
			return "", false
		}
		b.WriteString(captured)
	}
	if b.Len() == 0 {
		return value, true
	}
	if len(value) > regexOutput-b.Len() {
		return "", false
	}
	b.WriteString(value)
	return b.String(), true
}
