package tavern

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Captured from TavernEngine.send through the Dart Stage1Harness with
// a deterministic zero-based draw. Optional nulls are part of the result.
func TestRollToolDartResults(t *testing.T) {
	cases := []struct{ raw, want string }{
		{`{"dice":"3d6-1","target":5,"label":" swim "}`, `{"dice":"3d6-1","count":3,"sides":6,"modifier":-1,"label":" swim ","target":5,"values":[1,2,3],"total":5,"pass":true}`},
		{`{"dice":"d2-0"}`, `{"dice":"d2-0","count":1,"sides":2,"modifier":0,"label":null,"target":null,"values":[2],"total":2,"pass":null}`},
		{`{"dice":"d8+1","label":"","target":6.0}`, `{"dice":"d8+1","count":1,"sides":8,"modifier":1,"label":"","target":6,"values":[5],"total":6,"pass":true}`},
		{`{"dice":"d6","dice":"d8"}`, `{"dice":"d8","count":1,"sides":8,"modifier":0,"label":null,"target":null,"values":[6],"total":6,"pass":null}`},
		{`{"dice":"d4","label":"🔑"}`, `{"dice":"d4","count":1,"sides":4,"modifier":0,"label":"🔑","target":null,"values":[3],"total":3,"pass":null}`},
	}
	calls := 0
	for _, c := range cases {
		p, err := parseToolRoll([]byte(c.raw))
		if err != nil {
			t.Fatal(err)
		}
		r, ok := p.draw(func(sides int) int { calls++; return (calls - 1) % sides })
		if !ok || string(encoded(r)) != c.want {
			t.Fatalf("unexpected roll %s", encoded(r))
		}
	}
	wire := `{
  "type": "function",
  "function": {
    "name": "roll",
    "strict": false,
    "description": "Roll the requested dice once and use the returned persisted result.",
    "parameters": {
      "type": "object",
      "additionalProperties": false,
      "required": [
        "dice"
      ],
      "properties": {
        "dice": {
          "type": "string",
          "description": "[N]dM with optional +K or -K; N 1..100, M 2..1000, K 0..1000000."
        },
        "label": {
          "type": "string",
          "maxLength": 256
        },
        "target": {
          "type": "integer",
          "minimum": -1000000,
          "maximum": 1000000
        }
      }
    }
  }
}`
	if !reflect.DeepEqual(storyJSON(encoded(rollTool())), storyJSON([]byte(wire))) {
		t.Fatal("roll tool declaration differs from Dart")
	}
}

func TestRollToolArguments(t *testing.T) {
	for _, dice := range []string{"D6", "0d6", "01d6", "d01", "d1", "101d6", "d1001", "d6+01", "d6+1000001", "d6-1000001", " d6", "d6 ", "d6\n", "2d6+1+1", "１d6", "d" + strings.Repeat("9", 100), "d6-" + strings.Repeat("9", 100)} {
		if _, err := parseToolRoll(encoded(storyObject{"dice": dice})); err["fieldPath"] != "dice" {
			t.Fatalf("accepted %q", dice)
		}
	}
	for _, c := range []struct{ raw, field string }{
		{`{}`, "dice"}, {`{"dice":6}`, "dice"}, {`{"Dice":"d6"}`, ""},
		{`{"dice":"d6","skill":"arcana"}`, ""}, {`{"dice":"d6","label":null}`, "label"},
		{`{"dice":"d6","label":"` + strings.Repeat("🧩", 128) + `a"}`, "label"},
		{`{"dice":"d6","target":null}`, "target"}, {`{"dice":"d6","target":1.5}`, "target"},
		{`{"dice":"d6","target":"5"}`, "target"}, {`{"dice":"d6","target":true}`, "target"},
		{`{"dice":"d6","target":-1000001}`, "target"}, {`{"dice":"d6","target":1000001}`, "target"},
	} {
		_, err := parseToolRoll([]byte(c.raw))
		if err["code"] != "invalid_argument" || err["fieldPath"] != c.field || strings.Contains(string(encoded(err)), "arcana") {
			t.Fatalf("unexpected error for %q: %v", c.raw, err)
		}
	}
	for raw, code := range map[string]string{`null`: "arguments_not_object", `[]`: "arguments_not_object", `{`: "invalid_arguments_json", `{"dice":"d6"} {}`: "invalid_arguments_json", `{"dice":"d6","target":1e400}`: "invalid_arguments_value"} {
		_, err := parseToolRoll([]byte(raw))
		if !reflect.DeepEqual(err, storyObject{"code": "invalid_arguments", "issues": []any{storyObject{"code": code, "field": "function.arguments"}}}) {
			t.Fatal(err)
		}
	}
}

func TestRollToolBoundsAndFailedDraw(t *testing.T) {
	p, err := parseToolRoll(encoded(storyObject{"dice": "100d1000-1000000", "target": -1000000, "label": strings.Repeat("🧩", 128)}))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := p.draw(func(sides int) int { return 0 })
	if !ok || len(r.Values) != 100 || r.Total != -999900 || !*r.Pass {
		t.Fatal(r)
	}
	for _, invalid := range []int{-1, p.Sides} {
		calls := 0
		r, ok = p.draw(func(sides int) int {
			calls++
			if calls == 2 {
				return invalid
			}
			return sides - 1
		})
		if ok || calls != 2 || r.Values != nil {
			t.Fatal("failed draw retried or exposed partial result")
		}
	}
	p, err = parseToolRoll([]byte(`{"dice":"d2+0","target":1e6}`))
	if err != nil {
		t.Fatal(err)
	}
	r, ok = p.draw(secureRollInt)
	if !ok || r.Total < 1 || r.Total > 2 || *r.Pass {
		t.Fatal(r)
	}
	var restored rollResult
	if json.Unmarshal(encoded(r), &restored) != nil || !reflect.DeepEqual(restored, r) {
		t.Fatal("roll cannot survive a receipt round trip")
	}
}
