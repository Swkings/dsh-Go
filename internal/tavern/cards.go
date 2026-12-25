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

func decodeMacroCard(id string, raw []byte) (macroCard, error) {
	raw, err := cardJSON(raw)
	if err != nil {
		return macroCard{}, err
	}
	var envelope struct {
		Spec string
		Data json.RawMessage
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return macroCard{}, errCard
	}
	switch envelope.Spec {
	case "chara_card_v2", "chara_card_v3":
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
			Talk  any                     `json:"talkativeness"`
			Depth struct{ Prompt string } `json:"depth_prompt"`
			Rules any                     `json:"regex_scripts"`
		}
	}
	json.Unmarshal(raw, &details)
	if data.Talk == nil {
		data.Talk = details.Extensions.Talk
	}
	card.Talkativeness = 0.5
	if n := worldNumber(data.Talk); data.Talk != nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
		card.Talkativeness = min(1, max(0, n))
	}
	return macroCard{Card: card, notes: details.CreatorNotes, version: details.Version, depth: details.Extensions.Depth.Prompt, rules: regexRows(details.Extensions.Rules)}, nil
}
