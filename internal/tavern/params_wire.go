package tavern

import (
	"math"
	"net/url"
	"strings"
)

// Empty means the original plain-chat path, with no local history budget
// or sampling settings sent to the provider. The same projection drives
// the settings view, ST prompt assembly and the HTTP request.
func (header node) effectiveParams(p *promptPreset) GenerationParams {
	imported := header.deepSeekSessionID() != ""
	if p == nil && !imported && header.Overrides == (GenerationParams{}) {
		return GenerationParams{}
	}
	values := GenerationParams{
		Temperature: new(1.0), TopP: new(1.0), PresencePenalty: new(0.0), FrequencyPenalty: new(0.0),
		Context: new(macroContextTokens), Response: new(macroResponseTokens),
	}
	if p != nil {
		// Native presets saved before sampling support only carry the two budgets.
		values.Context, values.Response = new(p.Context), new(p.Response)
		values = values.overlay(p.Params)
	}
	values = values.overlay(header.Overrides)
	if imported {
		values.Context = new(max(*values.Context, deepSeekContext))
		values.Response = new(max(*values.Response, deepSeekReply))
	}
	return values
}

func deepSeekEndpoint(target string) bool {
	u, _ := url.Parse(target)
	return strings.EqualFold(u.Hostname(), "api.deepseek.com")
}

// Explicit provider fields only. openai_max_context belongs to the local
// prompt assembler and no transport settings are taken from a preset.
func (p GenerationParams) applyRequest(target string, request map[string]any) {
	if p.Temperature != nil {
		request["temperature"] = *p.Temperature
	}
	if p.TopP != nil {
		v := *p.TopP
		if (v == 0 || math.IsNaN(v)) && deepSeekEndpoint(target) {
			v = 0x1p-52 // ST's Number.EPSILON
		}
		request["top_p"] = v
	}
	if p.PresencePenalty != nil {
		request["presence_penalty"] = *p.PresencePenalty
	}
	if p.FrequencyPenalty != nil {
		request["frequency_penalty"] = *p.FrequencyPenalty
	}
	if p.Response != nil {
		request["max_tokens"] = *p.Response
	}
}
