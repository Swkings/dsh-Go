package tavern

import (
	"cmp"
	"math"
)

// A nil field inherits its value. Explicit zeroes are valid overrides.
type GenerationParams struct {
	Temperature      *float64 `json:"temperature,omitempty"`
	TopP             *float64 `json:"top_p,omitempty"`
	PresencePenalty  *float64 `json:"presence_penalty,omitempty"`
	FrequencyPenalty *float64 `json:"frequency_penalty,omitempty"`
	Context          *int     `json:"openai_max_context,omitempty"`
	Response         *int     `json:"openai_max_tokens,omitempty"`
}

func (base GenerationParams) overlay(over GenerationParams) GenerationParams {
	return GenerationParams{
		Temperature:      cmp.Or(over.Temperature, base.Temperature),
		TopP:             cmp.Or(over.TopP, base.TopP),
		PresencePenalty:  cmp.Or(over.PresencePenalty, base.PresencePenalty),
		FrequencyPenalty: cmp.Or(over.FrequencyPenalty, base.FrequencyPenalty),
		Context:          cmp.Or(over.Context, base.Context),
		Response:         cmp.Or(over.Response, base.Response),
	}
}

func generationParams(data map[string]any) GenerationParams {
	// ST applies JS Number to supplied values, including null (zero).
	number := func(key string) *float64 {
		v, ok := data[key]
		if !ok {
			return nil
		}
		n := worldNumber(v)
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return nil
		}
		return &n
	}
	tokens := func(key string) *int {
		n := number(key)
		if n == nil || *n < math.MinInt || *n >= math.MaxInt+1 {
			return nil
		}
		return new(int(*n))
	}
	return GenerationParams{
		Temperature:      number("temperature"),
		TopP:             number("top_p"),
		PresencePenalty:  number("presence_penalty"),
		FrequencyPenalty: number("frequency_penalty"),
		Context:          tokens("openai_max_context"),
		Response:         tokens("openai_max_tokens"),
	}
}
