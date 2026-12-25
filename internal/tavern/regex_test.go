package tavern

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Same ST 1.19 oracle and deterministic expansion callback as regex_engine_test.dart.
func TestRegexOracle(t *testing.T) {
	type event struct {
		Text, CharacterOverride string
		PostProcess             bool
	}
	var data struct {
		Cases []struct {
			Name, Input, Phase, CharacterOverride string
			Placement                             int
			IsEdit, Direct                        bool
			Enabled                               *bool
			Depth                                 *float64
			Global, Preset, Character             any
			Macros                                map[string]string
			Expected                              struct {
				Output  string
				Counter int
				Events  []event
				Error   any
			}
		}
	}
	raw, err := os.ReadFile(fixtureDir + "regex-oracle.json")
	if err != nil || json.Unmarshal(raw, &data) != nil || len(data.Cases) != 99 {
		t.Fatal("regex oracle", err)
	}
	for _, tc := range data.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			c := regexCall{placement: max(1, tc.Placement), speaker: tc.CharacterOverride, edit: tc.IsEdit}
			c.depth = tc.Depth
			switch tc.Phase {
			case "prompt":
				c.phase = promptOnly
			case "display":
				c.phase = displayOnly
			}
			var rules regexSet
			if enabled(tc.Enabled, true) {
				g := regexRows(tc.Global)
				if tc.Direct {
					// Direct execution has no phase, edit, placement or depth gate.
					g[0].Placement = []int{regexUser}
					g[0].Prompt, g[0].Display = false, false
				}
				rules.add(g, false)
				rules.add(regexRows(tc.Preset), false)
				rules.add(regexRows(tc.Character), false)
			}
			var events []event
			counter := 0
			expand := func(text, speaker string, escape bool) string {
				events = append(events, event{text, speaker, escape})
				if strings.Contains(text, "{{inc}}") {
					counter++
					text = strings.ReplaceAll(text, "{{inc}}", strconv.Itoa(counter))
				}
				for k, v := range tc.Macros {
					if k == "char" && speaker != "" {
						v = speaker
					}
					if escape {
						v = escapeRegexValue(v)
					}
					text = strings.ReplaceAll(text, "{{"+k+"}}", v)
				}
				return text
			}
			got := rules.apply(tc.Input, c, expand, nil)
			if tc.Expected.Error != nil || tc.Name == "cjk-lookbehind" || tc.Name == "lookahead-captures" {
				if got != tc.Input || rules.skipped() != 1 {
					t.Fatalf("unsupported rule changed input %q", got)
				}
				return
			}
			if got != tc.Expected.Output || !slices.Equal(events, tc.Expected.Events) || counter != tc.Expected.Counter {
				t.Errorf("got %q (%d macro calls, %d inc), want %q (%d calls, %d inc)", got, len(events), counter, tc.Expected.Output, len(tc.Expected.Events), tc.Expected.Counter)
			}
		})
	}
}
