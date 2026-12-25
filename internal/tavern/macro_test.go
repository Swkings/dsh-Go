package tavern

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMacroTimeOracle(t *testing.T) {
	raw, err := os.ReadFile(fixtureDir + "macro-oracle.json")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		TimeFormats []struct {
			Now              time.Time
			Locale           string
			Offset           int
			Format, Expected string
		}
		TimeDiffs []struct{ Locale, Left, Right, Expected string }
	}
	if err = json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	for i, vector := range data.TimeFormats {
		t.Run(fmt.Sprintf("format_%d", i), func(t *testing.T) {
			m := newMacros(macroCard{}, "")
			m.clock = macroClock{now: vector.Now.In(time.FixedZone("", vector.Offset*60)), chinese: vector.Locale == "zh-cn"}
			if got := m.expand("{{datetimeformat::" + vector.Format + "}}"); got != vector.Expected {
				t.Fatalf("%q: got %q want %q", vector.Format, got, vector.Expected)
			}
		})
	}
	for i, vector := range data.TimeDiffs {
		t.Run(fmt.Sprintf("diff_%d", i), func(t *testing.T) {
			m := newMacros(macroCard{}, "")
			m.clock.chinese = vector.Locale == "zh-cn"
			if got := m.expand("{{timeDiff::" + vector.Left + "::" + vector.Right + "}}"); got != vector.Expected {
				t.Fatalf("got %q want %q", got, vector.Expected)
			}
		})
	}
}

// The legacy fixture stores the default modern engine's outputs alongside
// the old behavior. Compare the rows using standalone, non-mutating macros.
func TestMacroCompatibilityOracle(t *testing.T) {
	raw, err := os.ReadFile(fixtureDir + "legacy-macro-oracle.json")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		LegacyCases []struct {
			ID, Text string
			Context  struct {
				UserName, CharName   string
				Original             *string
				ReplaceCharacterCard bool
				Random               float64
				Card                 Card
			}
			Modern *struct{ Output string }
		}
	}
	if err = json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	for _, row := range data.LegacyCases {
		switch row.ID {
		case "spaces-case", "block-reverse", "reverse-one-colon", "reverse-two-colons", "reverse-multiline", "escaped-braces",
			"original-single-consumption", "space-and-counted-newline", "random-double-colon-padding", "random-single-colon-padding",
			"roll-double-colon-deterministic-d1", "roll-single-colon-deterministic-d1", "base-mode-known-fields", "old-vs-new-field-names",
			"cross-field-reference", "false-branch-side-effect", "unused-eager-field":
		default:
			continue
		}
		t.Run(row.ID, func(t *testing.T) {
			c := row.Context
			c.Card.Name = c.CharName
			m := newMacros(macroCard{Card: c.Card}, c.UserName)
			m.random = func() float64 { return c.Random }
			if got := m.evaluate(row.Text, !c.ReplaceCharacterCard, c.Original); got != row.Modern.Output {
				t.Fatalf("%s: %q, expected %q", row.Text, got, row.Modern.Output)
			}
		})
	}
}

func TestMacroScopes(t *testing.T) {
	m := newMacros(macroCard{Card: Card{Name: "C"}}, "U")
	m.random = func() float64 { t.Fatal("inactive branch drew random"); return 0 }
	for _, row := range [][2]string{
		{"{{USER}}/<bot>/<CHAR>/<group>/<charIfNotGroup>", "U/C/C/C/C"},
		{"{{reverse::x{{user}}😀}}", "😀Ux"},
		{"{{unknown :: {{user}} :: tail }}", "{{unknown :: U :: tail }}"},
		{"{{user::{{char}}}}", "{{user::C}}"},
		{"{{reverse a b}}|{{reverse:a::b}}|{{reverse::a::b}}", "b a|b::a|{{reverse::a::b}}"},
		{"{{space::0}}X{{newline::2}}", "X\n\n"},
		{"{{space::+2}}|{{space::-1}}", "{{space::+2}}|{{space::-1}}"},
		{"{{space::{{space}}2{{space}}}}", "  "},
		{"{{trim}}\n    first\n      second\n  last\n{{/trim}}", "first\n  second\nlast"},
		{"{{#trim}}\n  keep\n{{/trim}}", "\n  keep\n"},
		{"{{user}}text{{/user}}", "{{user}}text{{/user}}"},
		{"{{! ? ~ > user}}", "U"},
		{"{{reverse}}A{{reverse}}bc{{/reverse}}D{{/reverse}}", "DbcA"},
		{"{{if true}}a{{if::true::b}}c{{/if}}", "abc"},
		{"{{if true}}A{{if false}}B{{else}}C{{/if}}D{{else}}E{{/if}}", "ACD"},
		{"a{{// x}}b{{//}}c{{user}}{{///}}d", "abd"},
		{"{{{user}}}", "{U}"},
		{"{{unknown {{user}}", "{{unknown U"},
		{"a\n\r\n{{trim}}\n\nb", "ab"},
		{"a {{trim}} b{{else}}", "a  b"},
		{"{{if false}}{{random::a::b}}{{else}}ok{{/if}}", "ok"},
		{"{{if::0::{{roll::d20}}}}", ""},
		{"{{if !off}}yes{{/if}}", "yes"},
		{"{{if::{{space}}::space is truthy}}", "space is truthy"},
		{"{{#if false}}\n  A\n{{else}}\n  B\n{{/if}}", "\n  B\n"},
		{"{{if user}}hello{{else}}empty{{/if}}", "hello"},
		{"{{setvar::x::v}}{{.x++}}{{script::untrusted}}", "v1{{script::untrusted}}"},
		{"{{space::999999999999999}}", "{{space::999999999999999}}"},
		{"{{datetimeformat::o}}", "o"},
	} {
		if got := m.expand(row[0]); got != row[1] {
			t.Errorf("%q: got %q want %q", row[0], got, row[1])
		}
	}
}

func TestMacroCharacterFields(t *testing.T) {
	m := newMacros(macroCard{Card: Card{Name: "Name", Nickname: "Nick", Description: " D {{user}} ", Personality: " P ", Scenario: " S ",
		System: "SYS", After: "POST", Greeting: " Hi {{char}} ", Alternates: []string{" One ", " Two "}, Examples: "U: hello<START>\n{{char}}: bye"},
		notes: " Notes ", depth: " Depth ", version: " 1 "}, "U")
	m.persona, m.model = " Persona ", "m"
	raw := "{{char}}|{{group}}|{{groupNotMuted}}|{{notChar}}|{{description}}|{{personality}}|{{scenario}}|{{persona}}|" +
		"{{charPrompt}}|{{charInstruction}}|{{creatorNotes}}|{{charDepthPrompt}}|{{version}}|{{char_version}}|" +
		"{{greeting}}|{{greeting::1}}|{{charFirstMessage::2}}|{{greeting::-1}}|{{greeting::9}}|{{model}}"
	if got := m.expand(raw); got != "Nick|Nick|Nick|U|D U|P|S|Persona|SYS|POST|Notes|Depth| 1 | 1 |Hi Nick|One|Two|||m" {
		t.Fatal(got)
	}
	if got := m.expand("{{mesExamples}}"); got != "<START>\nU: hello\n<START>\nNick: bye\n" {
		t.Fatal(got)
	}
	m.Description = "A{{description}}{{personality}}B"
	if got := m.expand("{{description}}"); got != "AB" {
		t.Fatal(got)
	}
	m.user = "{{char}}"
	if got := m.expand("{{user}}"); got != "{{char}}" {
		t.Fatal("macro result evaluated twice", got)
	}
	m.clock.now = time.Date(2024, 3, 1, 2, 7, 0, 0, time.FixedZone("", 8*3600))
	if got := m.expand("{{time}}|{{date}}|{{weekday}}|{{isotime}}|{{isodate}}|{{time_UTC-5}}|{{time::UTC+16}}"); got != "2:07 AM|March 1, 2024|Friday|02:07|2024-03-01|1:07 PM|6:23 PM" {
		t.Fatal(got)
	}
	calls := 0
	m.random = func() float64 { calls++; return 0.5 }
	if got := m.expand("{{unknown::{{roll::d6}}}}"); got != "{{unknown::4}}" || calls != 1 {
		t.Fatal("repeated evaluation", got, calls)
	}
	if got := m.expand(strings.Repeat("{{x::", 50) + "{{char}}" + strings.Repeat("}}", 50)); !strings.Contains(got, "Nick") {
		t.Fatal(got)
	}
}
