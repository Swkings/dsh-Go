package tavern

import (
	"bufio"
	"bytes"
	"cmp"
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
	if strings.TrimSpace(text) == "" || strings.TrimSpace(channel.Model) == "" {
		return Chat{}, errors.New("tavern/missing-input")
	}
	run, err := l.beginModelTurn(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	defer run.end()
	if run.group != nil {
		return Chat{}, errors.New("tavern/group-requires-send")
	}
	return run.generate(ctx, cardID, text, false, channel, emit)
}

func (l *Library) Regenerate(ctx context.Context, cardID, id string, node int, channel Channel, emit func(string)) (Chat, error) {
	return l.regenerate(ctx, cardID, id, node, channel, Channel{}, false, emit)
}

func (l *Library) regenerate(ctx context.Context, cardID, id string, target int, channel, helper Channel, groupOnly bool, emit func(string)) (Chat, error) {
	if target < 1 {
		return Chat{}, errNode
	}
	run, err := l.beginModelTurn(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	defer run.end()
	if !groupOnly && run.group != nil {
		return Chat{}, errors.New("tavern/group-requires-send")
	}
	if groupOnly && run.group == nil {
		return Chat{}, errNoGroup
	}
	t := run.t
	for run.parent != 0 && run.parent != target {
		run.parent = t[run.parent].Parent
	}
	if run.parent == 0 || t[target].role() != "assistant" || !t[target].visible() {
		return Chat{}, errNode
	}
	actor := cardID
	if run.group != nil {
		actor = t[target].SpeakerID
		member, err := run.group.speaker(actor)
		if err != nil {
			return Chat{}, err
		}
		channel = member.channel(channel, helper)
	}
	run.parent = t[target].Parent
	t[run.parent].Next = 0
	return run.generate(ctx, actor, "", true, channel, emit)
}

// A group holds a single busy slot across its user write and every actor.
type modelTurn struct {
	lib            *Library
	id, path, host string
	t              tree
	parent         int
	group          *groupRoster
	books          []worldBook
}

func (l *Library) beginModelTurn(cardID, id string) (*modelTurn, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.busy[id] {
		return nil, errors.New("tavern/chat-busy")
	}
	path, err := l.path(cardID, id)
	if err != nil {
		return nil, err
	}
	t, err := readTree(path)
	if err != nil {
		return nil, err
	}
	group, err := l.roster(t[0].Group)
	if err != nil {
		return nil, err
	}
	if l.busy == nil {
		l.busy = make(map[string]bool)
	}
	l.busy[id] = true
	parent := 0
	for t[parent].Next != 0 {
		parent = t[parent].Next
	}
	return &modelTurn{lib: l, id: id, host: cardID, path: path + ".tree", t: t, parent: parent, group: group}, nil
}

func (run *modelTurn) end() {
	run.lib.mu.Lock()
	delete(run.lib.busy, run.id)
	run.lib.mu.Unlock()
}

func (run *modelTurn) macros(actor string) (macroContext, macroVars, error) {
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	return run.lib.actorMacros(actor, run.id, run.t, run.parent, run.group)
}

func (run *modelTurn) commit(ctx context.Context, before, after macroVars) error {
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	return run.lib.saveTurn(run.path, encoded(run.t), before, after)
}

func (run *modelTurn) generate(ctx context.Context, actor, text string, regenerate bool, channel Channel, emit func(string)) (Chat, error) {
	if err := run.loadTurnBooks(); err != nil {
		return Chat{}, err
	}
	regex, err := run.reply(ctx, actor, text, regenerate, channel, emit)
	if err != nil {
		return Chat{}, err
	}
	return run.lib.displayChat(run.host, run.id, run.t, regex)
}

func (run *modelTurn) reply(ctx context.Context, actor, text string, regenerate bool, channel Channel, emit func(string)) (regexSet, error) {
	if strings.TrimSpace(channel.Model) == "" {
		if run.group != nil {
			return nil, errors.New("tavern/group-model")
		}
		return nil, errors.New("tavern/missing-input")
	}
	turn, globals, err := run.macros(actor)
	if err != nil {
		return nil, err
	}
	turn.model = channel.Model
	if regenerate {
		turn.generation = "regenerate"
	}
	chat := run.t.chat(run.id)
	messages, state, err := turn.worldPrompt(ctx, run.t, chat, text, run.books)
	if err != nil {
		return nil, err
	}
	if len(messages) == 0 {
		return nil, errPreset
	}
	reply, err := channel.Complete(ctx, messages, emit)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if text != "" {
		run.parent = run.t.append(run.parent, messageRow(chat.User, turn.lastUser, true))
		if err = run.t[run.parent].putMacroState(turn.userState); err != nil {
			return nil, err
		}
	}
	// The ST output hook observes the complete raw reply exactly once, never
	// a partial transport chunk. Its replacement macros share this turn.
	turn.last, turn.lastChar = reply, reply
	turn.messages++
	reply = turn.applyRegex(reply, regexCall{placement: regexAI})
	name := turn.Name
	if run.group != nil {
		name = cmp.Or(turn.Nickname, name)
	}
	child := run.t.append(run.parent, messageRow(name, reply, false))
	if run.group != nil {
		run.t[child].SpeakerID = actor
	}
	run.t[child].World = state
	if err = run.t[child].putMacroState(turn.snapshot()); err != nil {
		return nil, err
	}
	if err = run.commit(ctx, globals, turn.global); err != nil {
		return nil, err
	}
	run.parent = child
	return turn.regex, nil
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
