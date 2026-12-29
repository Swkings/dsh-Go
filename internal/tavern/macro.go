package tavern

import (
	"cmp"
	"math/rand/v2"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	macroContextTokens  = 4095
	macroResponseTokens = 300
)

type macroCard struct {
	Card
	notes, depth, version string
	rules                 []regexRule
	profile               regexProfile
	mayHaveScripts        bool
}

type macroContext struct {
	stateTurn   *stateTurn
	packs       *packTurn
	packSources map[[2]string]packWorldSource
	group       *groupRoster
	beat        string
	prefetch    map[DirectorReference]bool
	macroCard
	regex                                   regexSet
	preset                                  *promptPreset
	injectPersona                           bool
	contextTokens, responseTokens           int
	user, model, input, generation, persona string
	last, lastUser, lastChar                string
	messages, swipe, swipes                 int
	previousUser                            time.Time
	clock                                   macroClock
	random                                  func() float64
	outlets                                 map[string][]string
	local, global                           macroVars
	hadVars                                 bool
	userState                               fields
	cardSystem, cardAfter, cardExamples     string
	chatID                                  string
	chatHash                                *float64
	reroll                                  any
}

func newMacros(card macroCard, user string) macroContext {
	return macroContext{macroCard: card, user: user, generation: "normal", random: rand.Float64, clock: macroClock{now: time.Now()},
		contextTokens: macroContextTokens, responseTokens: macroResponseTokens, local: macroVars{}, global: macroVars{}}
}

// Per expansion. Fields resolve once in base mode, which suppresses other
// card fields and the outer {{original}}, preventing cross-field recursion.
type macroEval struct {
	*macroContext
	base                bool
	original            *string
	consumed            bool
	cache               map[string]string
	alternates          []string
	limit               int
	source, contentHash string
	escape              bool
}

func (m *macroContext) expand(text string) string { return m.evaluate(text, false, nil) }
func (m *macroContext) baseField(text string) string {
	return strings.ReplaceAll(m.evaluate(trimWorldSpace(text), true, nil), "\r", "")
}

func (m *macroContext) evaluate(text string, base bool, original *string) string {
	return m.transform(text, base, original, false)
}

func (m *macroContext) transform(text string, base bool, original *string, escape bool) string {
	if !strings.Contains(text, "{{") && !strings.ContainsAny(text, "<\\") {
		return text
	}
	e := macroEval{macroContext: m, base: base, original: original, source: text, limit: max(1<<20, len(text)), escape: escape}
	output := e.render(prepareMacros(text), 0, 0)
	if strings.Contains(output, "\\") {
		output = macroEscaped.Replace(output)
	}
	return macroTrim.ReplaceAllString(output, "")
}

var (
	macroExample = regexp.MustCompile(`(?i)<START>`)
	macroInteger = regexp.MustCompile(`^-?[0-9]+$`)
	macroDice    = regexp.MustCompile(`(?i)^(?:([1-9][0-9]*)?d)?([1-9][0-9]*)([+-][0-9]+)?$`)
)

func (m *macroEval) field(key, raw string) string {
	if m.base {
		return ""
	}
	if value, ok := m.cache[key]; ok {
		return value
	}
	if m.cache == nil {
		m.cache = map[string]string{}
	}
	value := m.baseField(raw)
	m.cache[key] = value
	return value
}

func formatExamples(value string) string {
	if value == "" || value == "<START>" {
		return ""
	}
	if !strings.HasPrefix(value, "<START>") {
		value = "<START>\n" + trimWorldSpace(value)
	}
	var out strings.Builder
	for _, part := range macroExample.Split(value, -1)[1:] {
		out.WriteString("<START>\n")
		out.WriteString(trimWorldSpace(part))
		out.WriteByte('\n')
	}
	return out.String()
}

func (m *macroEval) resolve(name string, args []string, scoped bool, offset int) (string, bool) {
	if len(args) > 0 && variableArity(name) == len(args) {
		return m.variable(name, args)
	}
	if len(args) == 0 {
		switch name {
		case "user", "notchar":
			return m.user, true
		case "char", "group", "groupnotmuted", "charifnotgroup":
			if m.group != nil && name != "char" {
				if name == "groupnotmuted" {
					return m.group.active, true
				}
				return m.group.all, true
			}
			return cmp.Or(m.Nickname, m.Name), true
		case "chardescription", "description":
			return m.field("description", m.Description), true
		case "charpersonality", "personality":
			return m.field("personality", m.Personality), true
		case "charscenario", "scenario":
			return m.field("scenario", m.Scenario), true
		case "charprompt":
			return m.field(name, m.System), true
		case "charinstruction":
			return m.field(name, m.After), true
		case "persona":
			return m.field(name, m.persona), true
		case "charcreatornotes", "creatornotes":
			return m.field("creatornotes", m.notes), true
		case "chardepthprompt":
			return m.field(name, m.depth), true
		case "mesexamplesraw":
			return m.field("examples", m.Examples), true
		case "mesexamples":
			return formatExamples(m.field("examples", m.Examples)), true
		case "charversion", "char_version", "version":
			if m.base {
				return "", true
			}
			return m.version, true
		case "original":
			if m.original == nil {
				return "", false
			}
			if m.consumed {
				return "", true
			}
			m.consumed = true
			return *m.original, true
		case "model":
			return m.model, true
		case "input":
			return m.input, true
		case "lastgenerationtype":
			return m.generation, true
		case "ismobile":
			return strconv.FormatBool(runtime.GOOS == "android" || runtime.GOOS == "ios"), true
		case "lastmessage":
			return m.last, true
		case "lastusermessage":
			return m.lastUser, true
		case "lastcharmessage":
			return m.lastChar, true
		case "lastmessageid", "currentswipeid", "lastswipeid":
			if m.messages == 0 {
				return "", true
			}
			if name == "lastmessageid" {
				return strconv.Itoa(m.messages - 1), true
			}
			if name == "currentswipeid" {
				return strconv.Itoa(m.swipe + 1), true
			}
			return strconv.Itoa(m.swipes), true
		case "maxcontext", "maxcontexttokens":
			return strconv.Itoa(m.contextTokens), true
		case "maxresponse", "maxresponsetokens":
			return strconv.Itoa(m.responseTokens), true
		case "maxprompt", "maxprompttokens":
			return strconv.Itoa(m.contextTokens - m.responseTokens), true
		case "noop", "else", "firstincludedmessageid", "firstdisplayedmessageid":
			return "", true
		case "date":
			return m.clock.format("LL"), true
		case "weekday":
			return m.clock.format("dddd"), true
		case "isotime":
			return m.clock.format("HH:mm"), true
		case "isodate":
			return m.clock.format("YYYY-MM-DD"), true
		case "idleduration", "idle_duration":
			if m.previousUser.IsZero() {
				return "just now", true
			}
			return m.clock.relative(m.clock.now, m.previousUser, false), true
		}
	}
	if len(args) == 1 {
		arg := args[0]
		switch name {
		case "//", "comment", "banned":
			return "", true
		case "reverse":
			r := []rune(arg)
			slices.Reverse(r)
			return string(r), true
		case "outlet":
			return strings.Join(m.outlets[arg], "\n"), true
		case "roll":
			return m.roll(arg)
		case "datetimeformat":
			return m.clock.format(arg), true
		}
	}
	if len(args) == 2 && name == "timediff" {
		return m.clock.difference(args[0], args[1]), true
	}
	if name == "random" || name == "pick" {
		if len(args) == 0 {
			return "", true
		}
		if len(args) == 1 {
			args = macroOptions(args[0])
		}
		if name == "pick" {
			return m.pick(args, offset), true
		}
		return args[int(m.random()*float64(len(args)))], true
	}
	if len(args) > 1 {
		return "", false
	}
	switch name {
	case "charfirstmessage", "greeting", "space", "newline":
		count := 1
		greeting := name == "greeting" || name == "charfirstmessage"
		if greeting {
			count = 0
		}
		if len(args) > 0 {
			value := trimWorldSpace(args[0])
			if !macroInteger.MatchString(value) {
				return "", false
			}
			var err error
			count, err = strconv.Atoi(value)
			if err != nil {
				return "", greeting
			}
		}
		if greeting {
			if count == 0 {
				return m.field("greeting", m.Greeting), true
			}
			if m.base || count < 0 {
				return "", true
			}
			if m.alternates == nil {
				m.alternates = make([]string, len(m.Alternates))
				for i, text := range m.Alternates {
					m.alternates[i] = m.baseField(text)
				}
			}
			if count > len(m.alternates) {
				return "", true
			}
			return m.alternates[count-1], true
		}
		if count < 0 || count > m.limit {
			return "", false
		}
		if name == "space" {
			return strings.Repeat(" ", count), true
		}
		return strings.Repeat("\n", count), true
	case "trim":
		if scoped {
			return args[0], true
		}
		return "{{trim}}", true
	case "time":
		if len(args) == 1 {
			return m.clock.atOffset(args[0]), true
		}
		return m.clock.format("LT"), true
	}
	return "", false
}

func macroOptions(value string) []string {
	if strings.Contains(value, "::") {
		options := strings.Split(value, "::")
		for i := range options {
			options[i] = trimWorldSpace(options[i])
		}
		return options
	}
	start := 0
	var options []string
	for i, r := range value {
		if r == ',' && (i == 0 || value[i-1] != '\\') {
			options = append(options, strings.ReplaceAll(trimWorldSpace(value[start:i]), `\,`, ","))
			start = i + 1
		}
	}
	return append(options, strings.ReplaceAll(trimWorldSpace(value[start:]), `\,`, ","))
}

func (m *macroEval) roll(value string) (string, bool) {
	match := macroDice.FindStringSubmatch(value)
	if match == nil || match[3] != "" && !strings.ContainsAny(value, "dD") {
		return "", true
	}
	count, err := strconv.Atoi(cmp.Or(match[1], "1"))
	if err != nil || count > m.limit {
		return "", false
	}
	sides, err := strconv.Atoi(match[2])
	if err != nil {
		return "", true
	}
	modifier, err := strconv.Atoi(cmp.Or(match[3], "0"))
	if err != nil {
		return "", true
	}
	total := 0.0
	for range count {
		total += 1 + float64(int(m.random()*float64(sides)))
	}
	return worldString(total + float64(modifier)), true
}
