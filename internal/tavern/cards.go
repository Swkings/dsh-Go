// Package tavern stores character cards and conversations independently of DSH.
package tavern

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
)

type Card struct {
	Talkativeness float64  `json:"talkativeness"`
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Personality   string   `json:"personality"`
	Scenario      string   `json:"scenario"`
	Greeting      string   `json:"first_mes"`
	Examples      string   `json:"mes_example"`
	System        string   `json:"system_prompt"`
	After         string   `json:"post_history_instructions"`
	Nickname      string   `json:"nickname"`
	Alternates    []string `json:"alternate_greetings"`
}

var errCard = errors.New("tavern/invalid-card")

func decodeCard(id string, raw []byte) (Card, error) {
	parsed, err := decodeMacroCard(id, raw)
	return parsed.Card, err
}

// CCv3 allows foreign fields. Struct decoding would let "Data", "Name" or
// "Extensions" replace the selected character or supply executable settings.
func v3CardData(raw []byte) (fields, bool) {
	var outer, data fields
	var spec string
	if json.Unmarshal(raw, &outer) != nil || json.Unmarshal(outer["spec"], &spec) != nil || spec != "chara_card_v3" {
		return nil, false
	}
	json.Unmarshal(outer["data"], &data)
	return data, true
}

func decodeV3Card(id string, data fields) (macroCard, error) {
	var card macroCard
	var talk any
	for key, dest := range map[string]any{
		"id": &card.ID, "talkativeness": &talk,
		"name": &card.Name, "description": &card.Description, "personality": &card.Personality,
		"scenario": &card.Scenario, "first_mes": &card.Greeting, "mes_example": &card.Examples,
		"system_prompt": &card.System, "post_history_instructions": &card.After,
		"nickname": &card.Nickname, "alternate_greetings": &card.Alternates,
	} {
		if raw := data[key]; raw != nil && json.Unmarshal(raw, dest) != nil {
			return macroCard{}, errCard
		}
	}
	if strings.TrimSpace(card.Name) == "" {
		return macroCard{}, errCard
	}
	card.ID = id
	var ext, depth fields
	json.Unmarshal(data["creator_notes"], &card.notes)
	json.Unmarshal(data["character_version"], &card.version)
	json.Unmarshal(data["extensions"], &ext)
	json.Unmarshal(ext["depth_prompt"], &depth)
	json.Unmarshal(depth["prompt"], &card.depth)
	if talk == nil {
		json.Unmarshal(ext["talkativeness"], &talk)
	}
	card.Talkativeness = cardTalkativeness(talk)
	var rules any
	json.Unmarshal(ext["regex_scripts"], &rules)
	card.rules = regexRows(rules)
	card.mayHaveScripts = ext["tavern_helper"] != nil || ext["TavernHelper_scripts"] != nil
	return card, nil
}

func decodeMacroCard(id string, raw []byte) (macroCard, error) {
	raw, err := cardJSON(raw)
	if err != nil {
		return macroCard{}, err
	}
	if data, ok := v3CardData(raw); ok {
		return decodeV3Card(id, data)
	}
	var envelope struct {
		Spec string
		Data json.RawMessage
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return macroCard{}, errCard
	}
	switch envelope.Spec {
	case "chara_card_v2":
		raw = envelope.Data
	case "": // V1 fields are at the document root.
	default:
		return macroCard{}, errors.New("tavern/unsupported-card")
	}
	var data struct {
		Card
		Talk any `json:"talkativeness"`
	}
	if json.Unmarshal(raw, &data) != nil || strings.TrimSpace(data.Name) == "" {
		return macroCard{}, errCard
	}
	card := data.Card
	card.ID = id
	var details struct {
		CreatorNotes string `json:"creator_notes"`
		Version      string `json:"character_version"`
		Extensions   struct {
			Talk   any                     `json:"talkativeness"`
			Depth  struct{ Prompt string } `json:"depth_prompt"`
			Rules  any                     `json:"regex_scripts"`
			Helper json.RawMessage         `json:"tavern_helper"`
			Legacy json.RawMessage         `json:"TavernHelper_scripts"`
		}
	}
	json.Unmarshal(raw, &details)
	if data.Talk == nil {
		data.Talk = details.Extensions.Talk
	}
	card.Talkativeness = cardTalkativeness(data.Talk)
	return macroCard{Card: card, notes: details.CreatorNotes, version: details.Version, depth: details.Extensions.Depth.Prompt,
		rules: regexRows(details.Extensions.Rules), mayHaveScripts: details.Extensions.Helper != nil || details.Extensions.Legacy != nil}, nil
}

func cardTalkativeness(value any) float64 {
	if n := worldNumber(value); value != nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
		return min(1, max(0, n))
	}
	return 0.5
}
