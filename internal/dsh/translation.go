package dsh

import (
	"cmp"
	"context"
	"errors"
	"slices"
)

type TranslationLimits struct {
	MaxTextChars   int64  `json:"maxTextChars"`
	Provider       string `json:"provider"`
	TargetLanguage string `json:"targetLanguage"`
}

var errTranslation = errors.New("cotTranslation/failed")

func (c *Client) TranslationLimits(ctx context.Context) (*TranslationLimits, error) {
	const method = "cotTranslation/limits"
	value, err := c.Call(ctx, method, nil)
	if err != nil {
		e, remote := errors.AsType[*RemoteError](err)
		if EndpointAbsent(err, method) || remote && e.Code == "gateway/lookup-not-found" && (e.endpoint == "" || e.endpoint == method) {
			return nil, nil
		}
		return nil, errTranslation
	}
	data := obj(value)
	prefs := obj(data["preferences"])
	if data == nil {
		return nil, errProtocol
	}
	limit, _ := integer(data["maxTextChars"])
	if limit <= 0 {
		limit = 4000
	}
	provider := cmp.Or(str(prefs["provider"]), "bing")
	if eligible := list(data["availableProviders"]); len(eligible) > 0 && !slices.Contains(eligible, any(provider)) {
		return nil, nil
	}
	return &TranslationLimits{MaxTextChars: limit, Provider: provider, TargetLanguage: cmp.Or(str(prefs["targetLanguage"]), "auto")}, nil
}

// The Host checks the chosen provider and language against its preferences.
// Never retry a rejected fragment against a different translation service.
func (c *Client) TranslateReasoning(ctx context.Context, id, provider, language, text string) (string, error) {
	value, err := c.Call(ctx, "cotTranslation/translate", object{"request": object{
		"sessionId": id, "provider": provider, "targetLanguage": language, "text": text,
	}})
	if err != nil || str(value) == "" {
		return "", errTranslation
	}
	return str(value), nil
}
