package social

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Model prompts also contain untrusted peer prose. Filter after decoding JSON
// so escaped values cannot hide contacts, URLs or credentials echoed by a model.
var (
	modelContact  = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*://|\bwww[.．｡])[^\s<>"'，。！？；、]+|(?:[\pL\pM\pN-]+[.．｡])+(?:[\pL\pM]{2,63}|xn--[a-z\d-]{2,59})(?::\d{1,5})?/[^\s<>"'，。！？；、]*`)
	modelResidual = regexp.MustCompile(`(?i)-----BEGIN [A-Z0-9 ]*PRIVATE KEY|(?:密码|口令|密钥|手机号码?|邮箱)[\s\pZ]*[:：=][\s\pZ]*[^•\s\pZ]`)
	modelPhone    = regexp.MustCompile(`(?:^|[^a-zA-Z0-9０-９])\+?(?:[0-9０-９][().\pZ\t‑–-]*){6,}[0-9０-９](?:$|[^a-zA-Z0-9０-９])`)
)

func modelText(text, key string, output bool) (string, error) {
	if (key != "" && strings.Contains(text, key)) || modelResidual.MatchString(text) {
		return "", errPrivate
	}
	// Retain only public material. A masked-only reply cannot satisfy any
	// required name or sentence field.
	clean := modelContact.ReplaceAllString(text, "•••")
	clean = modelPhone.ReplaceAllStringFunc(clean, func(run string) string {
		start := strings.IndexAny(run, "+0123456789０１２３４５６７８９")
		last := strings.LastIndexAny(run, "0123456789０１２３４５６７８９")
		_, size := utf8.DecodeRuneInString(run[last:])
		return run[:start] + "•••" + run[last+size:]
	})
	if RequirePublicText(clean) != nil || output && strings.TrimSpace(clean) == "•••" {
		return "", errPrivate
	}
	return clean, nil
}

func filterScene(value any, key string, output bool) (any, error) {
	switch v := value.(type) {
	case string:
		return modelText(v, key, output)
	case []any:
		for i, item := range v {
			cleaned, err := filterScene(item, key, output)
			if err != nil {
				return nil, err
			}
			v[i] = cleaned
		}
	case map[string]any:
		for name, item := range v {
			cleaned, err := filterScene(item, key, output)
			if err != nil {
				return nil, err
			}
			v[name] = cleaned
		}
	}
	return value, nil
}

func modelInput(scene any, key string) ([]byte, error) {
	raw, err := json.Marshal(scene)
	if err != nil {
		return nil, errInvalid
	}
	value, err := filterScene(parseObject(raw), key, false)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func modelOutput(raw []byte, output any, key string) error {
	raw = bytes.TrimSpace(raw)
	fence := []byte("```")
	if bytes.HasPrefix(raw, fence) && bytes.HasSuffix(raw, fence) {
		_, raw, _ = bytes.Cut(raw, []byte("\n"))
		raw = bytes.TrimSuffix(raw, fence)
	}
	obj := parseObject(raw)
	if obj == nil {
		return errInvalid
	}
	value, err := filterScene(obj, key, true)
	if err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil || json.Unmarshal(data, output) != nil {
		return errInvalid
	}
	return nil
}
