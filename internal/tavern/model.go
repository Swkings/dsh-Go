package tavern

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Channel struct {
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	Key      string `json:"key"`
}

func (l *Library) Generate(ctx context.Context, cardID, id, text string, channel Channel, emit func(string)) (Chat, error) {
	return l.generate(ctx, cardID, id, text, 0, channel, emit)
}

func (l *Library) Regenerate(ctx context.Context, cardID, id string, node int, channel Channel, emit func(string)) (Chat, error) {
	if node < 1 {
		return Chat{}, errNode
	}
	return l.generate(ctx, cardID, id, "", node, channel, emit)
}

func (l *Library) generate(ctx context.Context, cardID, id, text string, target int, channel Channel, emit func(string)) (Chat, error) {
	if target == 0 && strings.TrimSpace(text) == "" || strings.TrimSpace(channel.Model) == "" {
		return Chat{}, errors.New("tavern/missing-input")
	}
	l.mu.Lock()
	if l.busy[id] {
		l.mu.Unlock()
		return Chat{}, errors.New("tavern/chat-busy")
	}
	if l.busy == nil {
		l.busy = make(map[string]bool)
	}
	l.busy[id] = true
	l.mu.Unlock()
	defer func() { l.mu.Lock(); delete(l.busy, id); l.mu.Unlock() }()

	path, err := l.path(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	t, err := readTree(path)
	if err != nil {
		return Chat{}, err
	}
	parent := 0
	for t[parent].Next != 0 && t[parent].Next != target {
		parent = t[parent].Next
	}
	if target != 0 {
		if t[parent].Next != target || t[target].role() != "assistant" || !t[target].visible() {
			return Chat{}, errNode
		}
		t[parent].Next = 0
	}
	chat := t.chat(id)
	_, books, err := l.loadBooks(cardID, t, false)
	if err != nil {
		return Chat{}, err
	}
	l.mu.Lock()
	turn, globals, err := l.chatMacros(cardID, id, t, parent)
	l.mu.Unlock()
	if err != nil {
		return Chat{}, err
	}
	turn.model = channel.Model
	messages, state, err := turn.worldPrompt(ctx, t, chat, text, books)
	if err != nil {
		return Chat{}, err
	}
	if len(messages) == 0 {
		return Chat{}, errPreset
	}
	reply, err := channel.Complete(ctx, messages, emit)
	if err != nil {
		return Chat{}, err
	}
	if err = ctx.Err(); err != nil {
		return Chat{}, err
	}
	if target == 0 {
		parent = t.append(parent, messageRow(chat.User, turn.lastUser, true))
		if err = t[parent].putMacroState(turn.userState); err != nil {
			return Chat{}, err
		}
	}
	// The ST output hook observes the complete raw reply exactly once, never
	// a partial transport chunk. Its replacement macros share this turn.
	turn.last, turn.lastChar = reply, reply
	turn.messages++
	reply = turn.applyRegex(reply, regexCall{placement: regexAI})
	child := t.append(parent, messageRow(turn.Name, reply, false))
	t[child].World = state
	if err = t[child].putMacroState(turn.snapshot()); err != nil {
		return Chat{}, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return Chat{}, err
	}
	if err = l.saveTurn(path+".tree", encoded(t), globals, turn.global); err != nil {
		return Chat{}, err
	}
	return l.displayChat(cardID, id, t, turn.regex)
}

func endpoint(base string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("tavern/invalid-endpoint")
	}
	local := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return "", errors.New("tavern/https-required")
	}
	path := strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/chat/completions")
	if strings.EqualFold(u.Hostname(), "api.deepseek.com") && (path == "" || path == "/v1") {
		path = "/beta"
	}
	u.Path = path + "/chat/completions"
	return u.String(), nil
}

func (channel Channel) Complete(ctx context.Context, messages []Message, emit func(string)) (string, error) {
	target, err := endpoint(channel.Endpoint)
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(map[string]any{"model": channel.Model, "messages": messages, "stream": true})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("tavern/invalid-endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if channel.Key != "" {
		req.Header.Set("Authorization", "Bearer "+channel.Key)
	}
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       5 * time.Minute,
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("tavern/model-unreachable")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tavern/model-http-%d", res.StatusCode)
	}
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media == "application/json" {
		var reply response
		if json.NewDecoder(res.Body).Decode(&reply) != nil || reply.Error != nil ||
			len(reply.Choices) == 0 || reply.Choices[0].Message.Content == "" {
			return "", errInvalidReply
		}
		return reply.Choices[0].Message.Content, nil
	}
	return streamReply(res.Body, emit)
}

type response struct {
	Error   any `json:"error"`
	Choices []struct {
		Delta   Message `json:"delta"`
		Message Message `json:"message"`
		Finish  string  `json:"finish_reason"`
	} `json:"choices"`
}

var errInvalidReply = errors.New("tavern/invalid-model-reply")

// HTTP chunks may split both UTF-8 characters and SSE lines. A dropped link
// without a finish marker must never be stored as a complete turn.
func streamReply(r io.Reader, emit func(string)) (string, error) {
	lines := bufio.NewReader(r)
	var reply strings.Builder
	var data []string
	finished := false
	for {
		line, err := lines.ReadString('\n')
		if err != nil && err != io.EOF {
			return "", errors.New("tavern/stream-interrupted")
		}
		line = strings.TrimRight(strings.TrimPrefix(line, "\ufeff"), "\r\n")
		if text, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(text, " "))
		}
		if (line == "" || err == io.EOF) && len(data) > 0 {
			event := strings.Join(data, "\n")
			data = nil
			if event == "[DONE]" {
				finished = true
				break
			}
			var frame response
			if json.Unmarshal([]byte(event), &frame) != nil || frame.Error != nil {
				return "", errInvalidReply
			}
			if len(frame.Choices) > 0 {
				part := frame.Choices[0]
				if part.Delta.Content != "" {
					reply.WriteString(part.Delta.Content)
					emit(part.Delta.Content)
				}
				if part.Finish != "" {
					finished = true
				}
			}
		}
		if err == io.EOF {
			break
		}
	}
	if !finished || reply.Len() == 0 {
		return "", errInvalidReply
	}
	return reply.String(), nil
}
