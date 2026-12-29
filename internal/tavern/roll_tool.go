package tavern

import (
	"crypto/rand"
	"encoding/json"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"unicode/utf8"
)

func rollTool() storyObject {
	params := stateToolObject(storyObject{
		"dice":   storyObject{"type": "string", "description": "[N]dM with optional +K or -K; N 1..100, M 2..1000, K 0..1000000."},
		"label":  storyObject{"type": "string", "maxLength": 256},
		"target": storyObject{"type": "integer", "minimum": -1000000, "maximum": 1000000},
	}, "dice")
	return storyObject{"type": "function", "function": storyObject{
		"name": "roll", "strict": false,
		"description": "Roll the requested dice once and use the returned persisted result.",
		"parameters":  params,
	}}
}

// Keep the original spelling and the distinction between absent and empty
// fields. Receipts always carry label, target and pass, even when null.
type rollParameters struct {
	Dice     string  `json:"dice"`
	Count    int     `json:"count"`
	Sides    int     `json:"sides"`
	Modifier int     `json:"modifier"`
	Label    *string `json:"label"`
	Target   *int    `json:"target"`
}

type rollResult struct {
	rollParameters
	Values []int `json:"values"`
	Total  int   `json:"total"`
	Pass   *bool `json:"pass"`
}

// The model tool has its own grammar. The prompt macro accepts other input.
var toolDicePattern = regexp.MustCompile(`^([1-9][0-9]*)?d([1-9][0-9]*)([+-](?:0|[1-9][0-9]*))?$`)

func parseToolRoll(raw []byte) (rollParameters, storyObject) {
	invalid := func(code string) (rollParameters, storyObject) {
		return rollParameters{}, storyObject{"code": "invalid_arguments", "issues": []any{
			storyObject{"code": code, "field": "function.arguments"},
		}}
	}
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return invalid("invalid_arguments_json")
	}
	args, ok := storyJSON(raw).(storyObject)
	if !ok {
		return invalid("arguments_not_object")
	}
	if !storyFinite(args) {
		return invalid("invalid_arguments_value")
	}

	reject := func(field, message string) (rollParameters, storyObject) {
		return rollParameters{}, storyObject{"code": "invalid_argument", "fieldPath": field, "message": message}
	}
	for key := range args {
		if key != "dice" && key != "label" && key != "target" {
			return reject("", "roll accepts only dice, label and target.")
		}
	}
	dice, ok := args["dice"].(string)
	if !ok {
		return reject("dice", "dice must be a string.")
	}
	m := toolDicePattern.FindStringSubmatch(dice)
	if m == nil {
		return reject("dice", "Expected [N]dM with an optional signed modifier.")
	}
	p := rollParameters{Dice: dice, Count: 1}
	// Atoi saturates on overflow, so even an arbitrarily long decimal is
	// rejected by the same bounds as the Dart integer parser.
	if m[1] != "" {
		p.Count, _ = strconv.Atoi(m[1])
	}
	p.Sides, _ = strconv.Atoi(m[2])
	if m[3] != "" {
		p.Modifier, _ = strconv.Atoi(m[3])
	}
	if p.Count > 100 || p.Sides < 2 || p.Sides > 1000 || p.Modifier < -1000000 || p.Modifier > 1000000 {
		return reject("dice", "Dice count, sides or modifier is outside its supported range.")
	}
	if rawLabel, present := args["label"]; present {
		label, ok := rawLabel.(string)
		if !ok || utf16Length(label) > 256 {
			return reject("label", "label must be a string of at most 256 UTF-16 units.")
		}
		p.Label = &label
	}
	if rawTarget, present := args["target"]; present {
		number, _ := rawTarget.(json.Number)
		n, err := number.Float64()
		if err != nil || n < -1000000 || n > 1000000 || math.Trunc(n) != n {
			return reject("target", "target must be an integer between -1000000 and 1000000.")
		}
		target := int(n)
		p.Target = &target
	}
	return p, nil
}

func secureRollInt(sides int) int {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(sides)))
	if err != nil {
		return -1
	}
	return int(n.Int64())
}

// Call only after the intent is durable. A broken random source leaves
// the result unresolved and must never trigger a redraw of that intent.
func (p rollParameters) draw(next func(int) int) (rollResult, bool) {
	result := rollResult{rollParameters: p, Values: make([]int, p.Count), Total: p.Modifier}
	for i := range result.Values {
		n := next(p.Sides)
		if n < 0 || n >= p.Sides {
			return rollResult{}, false
		}
		result.Values[i] = n + 1
		result.Total += n + 1
	}
	if p.Target != nil {
		pass := result.Total >= *p.Target
		result.Pass = &pass
	}
	return result, true
}
