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

func (l *Library) Generate(ctx context.Context, cardID, id, text string, channel, helper Channel, emit func(string)) (Chat, error) {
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
	run.captureDirector(channel, helper, "normal")
	chat, err := run.generate(ctx, cardID, text, "normal", channel, emit)
	if err == nil {
		run.offerScriptEvent(ctx, &chat, regexAI)
	}
	return chat, err
}

func (l *Library) Regenerate(ctx context.Context, cardID, id string, node int, channel, helper Channel, emit func(string)) (Chat, error) {
	return l.regenerate(ctx, cardID, id, node, channel, helper, false, emit)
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
	if run.parent == 0 || !t[target].visible() || t[target].placement() != regexAI {
		return Chat{}, errNode
	}
	actor, speaker, err := run.speaker(target, channel, helper)
	if err != nil {
		return Chat{}, err
	}
	run.parent = t[target].Parent
	t[run.parent].Next = 0
	run.captureDirector(channel, helper, "regenerate")
	return run.generate(ctx, actor, "", "regenerate", speaker, emit)
}

// A group holds a single busy slot across its user write and every actor.
type modelTurn struct {
	lib            *Library
	id, path, host string
	t              tree
	parent         int
	group          *groupRoster
	books          []worldBook
	packs          *packTurn
	director       *directorPlan
	auxiliary      Channel
	more           bool
	receipt        *scriptOffer
	mayHaveScripts bool
	blankReply     bool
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
	packs, err := l.capturePacks(cardID, id, group, true)
	if err != nil {
		return nil, err
	}
	host, err := l.hostGameplay(path, t)
	packs.state, packs.story, packs.events = host.state, host.story, host.events
	if err != nil && !errors.Is(err, errDirectorProtected) {
		return nil, err
	}
	if l.busy == nil {
		l.busy = make(map[string]bool)
	}
	l.busy[id] = true
	// A new turn takes precedence even if the earlier model answers later.
	if host.card != nil && (host.story == nil || !host.story.protected) {
		l.nextScriptTurn(cardID, id, t)
	} else {
		l.clearScriptContext()
	}
	parent := 0
	for t[parent].Next != 0 {
		parent = t[parent].Next
	}
	return &modelTurn{lib: l, id: id, host: cardID, path: path + ".tree", t: t, parent: parent, group: group, packs: packs, receipt: l.scriptOffer}, nil
}

func (run *modelTurn) end() {
	run.lib.mu.Lock()
	// Only a successfully published, consecutive event can keep the guest.
	if p := run.lib.listener; p != nil && run.receipt != nil && run.lib.scriptOffer == run.receipt &&
		!run.receipt.claimed && !run.receipt.matchesList(p.key, p.digests) {
		run.lib.stopScriptListener()
	}
	delete(run.lib.busy, run.id)
	run.lib.mu.Unlock()
}

func (run *modelTurn) macros(actor string) (macroContext, macroVars, error) {
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	// A group may pause between speakers while bindings change in the UI.
	if run.group != nil {
		if err := run.packs.check(run.lib); err != nil {
			return macroContext{}, nil, err
		}
	}
	m, globals, err := run.lib.actorMacros(actor, run.id, run.t, run.parent, run.group, run.packs)
	run.mayHaveScripts = m.mayHaveScripts || m.preset != nil && m.preset.Scripts != nil
	return m, globals, err
}

func (run *modelTurn) commit(ctx context.Context, before, after macroVars) error {
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := run.packs.check(run.lib); err != nil {
		return err
	}
	return run.lib.saveTurn(run.path, encoded(run.t), before, after)
}

func (run *modelTurn) generate(ctx context.Context, actor, text, generation string, channel Channel, emit func(string)) (Chat, error) {
	if err := run.loadTurnBooks(); err != nil {
		return Chat{}, err
	}
	regex, err := run.reply(ctx, actor, text, generation, channel, emit)
	if err != nil {
		return Chat{}, err
	}
	return run.view(regex)
}

func (run *modelTurn) view(regex regexSet) (Chat, error) {
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	chat, err := run.lib.storedChat(strings.TrimSuffix(run.path, ".tree"), run.host, run.id, run.t, regex)
	if state := run.t[run.parent].World; state != nil {
		chat.PackIssues = state.packIssues
	}
	return chat, err
}

type modelAnswer struct {
	macroContext
	before macroVars
	state  *worldState
	text   string
	usage  *ReportedUsage
	finish string
}

func (run *modelTurn) request(ctx context.Context, actor, text, generation string, channel Channel, emit func(string)) (*modelAnswer, error) {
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
	turn.model, turn.generation = channel.Model, generation
	if err = run.prepareTools(&turn, actor, channel.Endpoint); err != nil {
		return nil, err
	}
	books := run.books
	if plan := run.replyPlan(); plan != nil {
		turn.applyDirector(plan.Output, plan.Allowed)
		books = run.t[0].Memories.withBook(books, turn.clock.now.UnixMilli())
	}
	books = run.t.withRemembered(books, run.parent, turn.clock.now.UnixMilli())
	chat := run.t.chat(run.id)
	messages, state, err := turn.worldPrompt(ctx, run.t, chat, text, books)
	if err != nil {
		return nil, err
	}
	if len(messages) == 0 {
		return nil, errPreset
	}
	prefix, postfix := "", ""
	if generation == "continue" {
		prefix = run.t[run.parent].text("mes")
		postfix = turn.postfix(prefix)
	}
	if postfix != "" {
		next, send := postfix, emit
		emit = func(delta string) {
			send(next + delta)
			next = ""
		}
	}
	var params GenerationParams
	if turn.preset != nil {
		params = turn.preset.Params
	}
	// Assembly may have yielded long enough for a binding to be withdrawn.
	if p := turn.stateTurn; p != nil && p.packEvents != nil && len(p.packEvents.pending) != 0 {
		run.lib.mu.Lock()
		err = run.packs.check(run.lib)
		run.lib.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	usage := wireUsage{requested: channel.Model, startedAtMs: time.Now().UnixMilli()}
	reply, err := channel.complete(ctx, messages, params, emit, &usage, turn.stateTurn)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	if reply == "" {
		postfix = ""
	}
	return &modelAnswer{turn, globals, state, prefix + postfix + reply, usage.last, usage.finish}, nil
}

func (run *modelTurn) reply(ctx context.Context, actor, text, generation string, channel Channel, emit func(string)) (regexSet, error) {
	turn, err := run.request(ctx, actor, text, generation, channel, emit)
	if err != nil {
		return nil, err
	}
	if text != "" {
		run.parent = run.t.append(run.parent, messageRow(turn.user, turn.lastUser, true))
		if err = run.t[run.parent].putMacroState(turn.userState); err != nil {
			return nil, err
		}
	}
	// The ST output hook observes the complete raw reply exactly once, never
	// a partial transport chunk. Its replacement macros share this turn.
	turn.last, turn.lastChar = turn.text, turn.text
	if generation != "continue" {
		turn.messages++
	}
	reply := turn.applyRegex(turn.text, regexCall{placement: regexAI})
	child := run.parent
	if generation == "continue" {
		run.t.forgetSource(child)
		run.t[child].Row["mes"] = encoded(reply)
		run.t[child].Swipe = reply
		run.t[0].Revision++
	} else {
		name := turn.Name
		if run.group != nil {
			name = cmp.Or(turn.Nickname, name)
		}
		child = run.t.append(run.parent, messageRow(name, reply, false))
		if run.group != nil {
			run.t[child].SpeakerID = actor
			run.t[child].DirectorEvent = run.group.directorEvents[actor]
		}
	}
	// Continuations replace the previous call's report, including when
	// the new call supplied none. Only commit publishes this private tree.
	run.t[child].Usage = turn.usage
	run.t[child].World = turn.state
	if err = run.t[child].putMacroState(turn.snapshot()); err != nil {
		return nil, err
	}
	if turn.stateTurn != nil {
		normal := turn.finish == "stop" || turn.finish == "tool_calls"
		if err = turn.stateTurn.settle(run.t, child, normal); err != nil {
			return nil, err
		}
		turn.stateTurn.bindTools(run.t, child, normal)
	}
	if err = turn.state.publishPack(&run.t[child], false); err != nil {
		return nil, err
	}
	schedule, err := run.directorTick(child, turn.finish)
	if err != nil {
		return nil, err
	}
	if err = run.commit(ctx, turn.before, turn.global); err != nil {
		return nil, err
	}
	run.parent = child
	// A blank speaker cannot issue a receipt, but the next member may.
	run.blankReply = strings.TrimSpace(turn.text) == ""
	if schedule {
		run.queueDirector()
	}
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

// DeepSeek beta uses a final assistant message as a completion prefix.
// Keep provider-specific fields out of stored messages and other providers.
func requestMessages(target string, messages []Message) any {
	last := len(messages) - 1
	if last < 0 || messages[last].Role != "assistant" {
		return messages
	}
	if !deepSeekEndpoint(target) {
		return messages
	}
	type wireMessage struct {
		Message
		Prefix bool `json:"prefix,omitempty"`
	}
	rows := make([]wireMessage, len(messages))
	for i, item := range messages {
		rows[i] = wireMessage{item, i == last}
	}
	return rows
}

func (channel Channel) Complete(ctx context.Context, messages []Message, emit func(string)) (string, error) {
	return channel.complete(ctx, messages, GenerationParams{}, emit, nil, nil)
}

func (channel Channel) complete(ctx context.Context, messages []Message, params GenerationParams, emit func(string), usage *wireUsage, state *stateTurn) (string, error) {
	target, err := endpoint(channel.Endpoint)
	if err != nil {
		return "", err
	}
	request := map[string]any{"model": channel.Model, "messages": requestMessages(target, messages), "stream": true}
	params.applyRequest(target, request)
	calls := state.authorize(request, deepSeekEndpoint(target), messages)
	if calls != nil && calls.snapshot != nil {
		return state.roll.complete(ctx, channel, target, request, messages, state, emit, usage)
	}
	return channel.exchange(ctx, target, request, emit, usage, calls)
}

func (channel Channel) exchange(ctx context.Context, target string, request map[string]any, emit func(string), usage *wireUsage, calls *stateToolCalls) (string, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	res, err := channel.completionRequest(ctx, target, body, "text/event-stream")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	media, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if media == "application/json" {
		var reply response
		var raw json.RawMessage
		if json.NewDecoder(res.Body).Decode(&raw) != nil || json.Unmarshal(raw, &reply) != nil || reply.Error != nil {
			return "", errInvalidReply
		}
		part := primaryChoice(reply.Choices)
		if part == nil || failedFinish(part.Finish) {
			return "", errInvalidReply
		}
		calls.observe(raw, false)
		if part.Message.Content == "" && !calls.hasOperations() {
			return "", errInvalidReply
		}
		usage.observe(reply)
		return part.Message.Content, nil
	}
	return streamModelReply(res.Body, emit, usage, calls)
}

func (channel Channel) completionRequest(ctx context.Context, target string, body []byte, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("tavern/invalid-endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", accept)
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
			return nil, ctx.Err()
		}
		return nil, errors.New("tavern/model-unreachable")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("tavern/model-http-%d", res.StatusCode)
	}
	return res, nil
}

func failedFinish(reason string) bool {
	return reason == "aborted" || reason == "insufficient_system_resource"
}

type response struct {
	Model   json.RawMessage        `json:"model"`
	Usage   json.RawMessage        `json:"usage"`
	Error   any                    `json:"error"`
	Choices []modelChoice[Message] `json:"choices"`
}

type modelChoice[T any] struct {
	Index   int64  `json:"index"`
	Delta   T      `json:"delta"`
	Message T      `json:"message"`
	Finish  string `json:"finish_reason"`
}

// Text, tools and the finish reason must belong to the same candidate.
func primaryChoice[T any](items []modelChoice[T]) *modelChoice[T] {
	for i := range items {
		if items[i].Index == 0 {
			return &items[i]
		}
	}
	return nil
}

var errInvalidReply = errors.New("tavern/invalid-model-reply")

// HTTP chunks may split both UTF-8 characters and SSE lines. A dropped link
// without a finish marker must never be stored as a complete turn.
func streamReply(r io.Reader, emit func(string)) (string, error) {
	return streamModelReply(r, emit, nil, nil)
}

func streamModelReply(r io.Reader, emit func(string), usage *wireUsage, calls *stateToolCalls) (string, error) {
	var reply strings.Builder
	finished := false
	done, err := readModelEvents(r, func(event []byte) error {
		var frame response
		if json.Unmarshal(event, &frame) != nil || frame.Error != nil {
			return errInvalidReply
		}
		calls.observe(event, true)
		usage.observe(frame)
		if part := primaryChoice(frame.Choices); part != nil {
			if part.Delta.Content != "" {
				reply.WriteString(part.Delta.Content)
				emit(part.Delta.Content)
			}
			if failedFinish(part.Finish) {
				return errInvalidReply
			}
			if part.Finish != "" {
				finished = true
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if (!done && !finished) || reply.Len() == 0 && !calls.hasOperations() {
		return "", errInvalidReply
	}
	return reply.String(), nil
}

// [DONE] terminates framing. The caller decides whether the corresponding
// completion is valid, e.g. a director also requires a normal finish_reason.
func readModelEvents(r io.Reader, consume func([]byte) error) (bool, error) {
	lines := bufio.NewReader(r)
	var data []string
	for {
		line, err := lines.ReadString('\n')
		if err != nil && err != io.EOF {
			return false, errors.New("tavern/stream-interrupted")
		}
		line = strings.TrimRight(strings.TrimPrefix(line, "\ufeff"), "\r\n")
		if text, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(text, " "))
		}
		if (line == "" || err == io.EOF) && len(data) > 0 {
			event := strings.Join(data, "\n")
			data = nil
			if event == "[DONE]" {
				return true, nil
			}
			if err := consume([]byte(event)); err != nil {
				return false, err
			}
		}
		if err == io.EOF {
			return false, nil
		}
	}
}
