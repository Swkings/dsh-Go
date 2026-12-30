package companionlight

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
)

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Match the original light context window before merging adjacent turns.
// Nothing in stored history may supply a system role.
func messages(history []Line) ([]message, error) {
	const window = 24
	if len(history) == 0 || history[len(history)-1].Role != "user" {
		return nil, ErrInvalid
	}
	if len(history) > window {
		history = history[len(history)-window:]
	}
	var out []message
	for _, line := range history {
		switch line.Role {
		case "assistant":
			if len(out) == 0 {
				continue
			}
		case "user":
		default:
			return nil, ErrInvalid
		}
		if n := len(out); n != 0 && out[n-1].Role == line.Role {
			out[n-1].Content += "\n" + line.Text
		} else {
			out = append(out, message{line.Role, line.Text})
		}
	}
	return out, nil
}

func request(ctx context.Context, mind Mind, system string, history []Line) (*http.Request, error) {
	target, err := mind.service()
	if err != nil {
		return nil, err
	}
	lines, err := messages(history)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"model": mind.Model, "stream": true}
	limit, tokens := "max_tokens", 4096
	if target.Hostname() == "api.deepseek.com" {
		tokens = 800
		body["thinking"] = map[string]string{"type": "disabled"}
	}
	if mind.API == OpenAICompletions {
		if target.Hostname() == "api.openai.com" {
			limit = "max_completion_tokens"
		}
		body["stream_options"] = map[string]bool{"include_usage": true}
		lines = append([]message{{"system", system}}, lines...)
	} else {
		body["system"] = system
	}
	body[limit], body["messages"] = tokens, lines
	data, err := json.Marshal(body)
	if err != nil {
		return nil, ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalid
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	key := strings.TrimSpace(mind.APIKey)
	if mind.API == AnthropicMessages {
		req.Header.Set("Anthropic-Version", "2023-06-01")
		if key != "" {
			req.Header.Set("X-Api-Key", key)
		}
	} else if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return req, nil
}

var (
	noCredit = regexp.MustCompile(`insufficient.{0,12}(quota|balance|credit|fund)|credit balance|arrearage|余额|欠费`)
	noModel  = regexp.MustCompile(`model.{0,80}not.{0,4}(exist|found)|(invalid|unknown) model|模型不存在`)
)

// Some providers report spent credit as a 403 or 429. The note is private
// and must never become an error message or a usage field.
func refusal(status int, note string) error {
	words := strings.ToLower(note)
	switch {
	case status == 402 || noCredit.MatchString(words):
		return ErrNoCredit
	case status == 401 || status == 403:
		return ErrBadKey
	case status == 404 || status == 400 && noModel.MatchString(words):
		return ErrNoModel
	case status == 429:
		return ErrBusy
	default:
		return ErrServer
	}
}
