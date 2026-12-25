package tavern

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestMacroVariableAndPickOracle(t *testing.T) {
	var oracle struct {
		Hashes []struct {
			Text     string
			Seed     int
			Expected int64
		}
		Picks []struct {
			ID, ChatID, Text, Expected string
			Card                       Card
			Reroll                     any
			Local                      macroVars
		}
		Variables []struct {
			ID, Text, Expected                     string
			Local, Global, AfterLocal, AfterGlobal macroVars
		}
	}
	raw, err := os.ReadFile(fixtureDir + "macro-oracle.json")
	if err != nil || json.Unmarshal(raw, &oracle) != nil || len(oracle.Hashes) == 0 || len(oracle.Picks) == 0 || len(oracle.Variables) == 0 {
		t.Fatal("missing oracle", err)
	}
	for _, row := range oracle.Hashes {
		if got := stStringHash(row.Text, row.Seed); got != row.Expected {
			t.Errorf("%q: got hash %d, want %d", row.Text, got, row.Expected)
		}
	}
	for _, row := range oracle.Picks {
		t.Run(row.ID, func(t *testing.T) {
			m := newMacros(macroCard{Card: row.Card}, "U")
			m.local, m.chatID, m.reroll = row.Local, row.ChatID, row.Reroll
			m.random = func() float64 { t.Fatal("pick consumed random"); return 0 }
			if got := m.expand(row.Text); got != row.Expected {
				t.Fatalf("%s: got %q want %q", row.Text, got, row.Expected)
			}
		})
	}
	for _, row := range oracle.Variables {
		t.Run(row.ID, func(t *testing.T) {
			m := newMacros(macroCard{}, "U")
			m.local, m.global = row.Local, row.Global
			if got := m.expand(row.Text); got != row.Expected || !reflect.DeepEqual(m.local, row.AfterLocal) || !reflect.DeepEqual(m.global, row.AfterGlobal) {
				t.Fatalf("%s: got %q local %v global %v, want %q local %v global %v", row.Text, got, m.local, m.global, row.Expected, row.AfterLocal, row.AfterGlobal)
			}
		})
	}
}

func TestMacroVariableExpressions(t *testing.T) {
	m := newMacros(macroCard{}, "")
	m.local = macroVars{"zero": "0", "nil": nil, "yes": "Y", "literal": "{{user}}"}
	m.global = macroVars{"no": "off"}
	for _, row := range [][2]string{
		{"{{.x = 003}}{{.x += 2}}{{.x++}}|{{.x--}}|{{.x -= 2}}{{.x}}|{{$x = global}}{{$x}}", "6|5|3|global"},
		{"{{.x -= nope}}{{.x}}|{{.my-long-name = ok}}{{.my-long-name}}", "3|ok"},
		{"{{.yes || {{incvar::bad}}}}|{{.yes ?? {{incvar::bad}}}}|{{.zero ?? {{incvar::bad}}}}|{{.nil ?? fallback}}|{{.zero || default}}|{{.missing ?? default}}", "Y|Y|0|0|default|default"},
		{"{{.new ??= {{incvar::counter}}}}|{{.new ??= {{incvar::counter}}}}|{{.zero ||= 003}}|{{.zero}}", "1|1|003|3"},
		{"{{.x == 003}}|{{.x == 3}}|{{.x != 003}}|{{.x > 2}}|{{.x >= 3}}|{{.x < 4}}|{{.x <= 3}}|{{.yes > 0}}|{{.missing >= 0}}", "false|true|true|true|true|true|true|false|true"},
		{"{{if .yes}}local{{/if}}{{if $no}}{{incvar::bad}}{{else}}global{{/if}}", "localglobal"},
		{"{{. \t\r\n z = A}}{{. z}}|{{$ z = B}}{{$ z}}", "A|B"},
		{"{{setvar::name}}  hello  {{/setvar}}{{.name}}|{{getvar::literal}}", "hello|{{user}}"},
		{"{{setglobalvarindex::obj::name::hello}}{{getglobalvarindex::obj::name}}|{{globalvarexists::obj}}|{{flushglobalvar::obj}}{{hasglobalvar::obj}}", "hello|true|false"},
		{"{{reverse::{{incvar::nested}}::b}}|{{.nested}}", "{{reverse::1::b}}|1"},
		{"{{setvarkey::a::4000000000::x}}{{hasvar::a}}|{{.x++garbage}}|{{setvar::::x}}", "false|{{.x++garbage}}|{{setvar::::x}}"},
		{"{{if false}}{{pick::a::b}}{{/if}}{{.yes ?? {{pick::a::b}}}}", "Y"},
	} {
		if got := m.expand(row[0]); got != row[1] {
			t.Errorf("%s: got %q want %q", row[0], got, row[1])
		}
	}
	if _, found := m.local["bad"]; found || m.local["counter"] != float64(1) || m.chatHash != nil {
		t.Fatal("lazy branch side effect", m.local)
	}
}

func TestMacroNonFiniteVariables(t *testing.T) {
	m := newMacros(macroCard{}, "")
	if got := m.expand("{{addvar::huge::1e309}}{{.huge}}|{{.list=[]}}{{.list-=Infinity}}{{.list}}"); got != "Infinity|[null]" {
		t.Fatal(got)
	}
	if got := string(encoded(m.local)); got != `{"huge":null,"list":"[null]"}` {
		t.Fatal("invalid persisted numeric value", got)
	}
}

func TestMacroAlternateGreetingCache(t *testing.T) {
	m := newMacros(macroCard{Card: Card{Alternates: []string{"{{incvar::x}}", "{{incvar::x}}"}}}, "")
	if got := m.expand("{{greeting::1}}|{{greeting::2}}|{{greeting::1}}"); got != "1|2|1" {
		t.Fatal(got)
	}
	if got := m.expand("{{greeting::1}}"); got != "3" || m.local.get("x") != "4" {
		t.Fatal(got, m.local)
	}
}
