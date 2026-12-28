package tavern

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"time"
)

// Same approximate text counter as the Dart prompt assembler.
func estimateWorldTokens(value string) int {
	cjk, other := 0, 0
	for _, r := range value {
		switch {
		case r >= 0x2e80 && r <= 0x9fff, r >= 0xf900 && r <= 0xfaff, r >= 0x20000 && r <= 0x323af, r >= 0xac00 && r <= 0xd7af:
			cjk++
		case r > 0xffff:
			other += 2
		default:
			other++
		}
	}
	return cjk + int(math.Ceil(float64(other)/3.6))
}

func (m *macroContext) history(t tree, chat Chat) (worldInput, time.Time) {
	profile := t[0].prompts().Persona
	m.persona, m.injectPersona = profile.Description, profile.DescriptionPosition == 0
	in := worldInput{Settings: defaultWorldSettings(), MaxContext: m.contextTokens - m.responseTokens,
		expand: m.expand, tokens: estimateWorldTokens, random: m.random}
	if cfg := t[0].WorldConfig; cfg != nil {
		in.Settings = cfg.Settings
		in.CharacterName, in.CharacterTags = cfg.Character, cfg.Tags
	}
	var userAt time.Time
	for i, message := range chat.Messages {
		n := t[chat.Branches[i].Node]
		speaker := m.user
		m.previousUser = userAt
		m.last = message.Content
		m.messages++
		if n.isNarrator() {
			speaker = "System"
		} else if message.Role == "assistant" {
			m.lastChar = m.last
			speaker = m.Name
			in.AssistantCount++
		} else {
			m.lastUser = m.last
			userAt = messageTime(n)
		}
		in.Messages = append(in.Messages, worldMessage{message.Content, cmp.Or(n.text("name"), speaker)})
	}
	if m.messages > 0 {
		branch := chat.Branches[m.messages-1]
		m.swipes = len(branch.Choices)
		m.swipe = slices.IndexFunc(branch.Choices, func(c Choice) bool { return branch.Node == c.Node })
	}
	return in, userAt
}

func (m *macroContext) worldPrompt(ctx context.Context, t tree, chat Chat, text string, books []worldBook) ([]Message, *worldState, error) {
	leaf := 0
	for t[leaf].Next != 0 {
		leaf = t[leaf].Next
	}
	in, userAt := m.history(t, chat)
	// The user input observes the prior turn. Card fields and world info
	// observe the expanded user message, including an empty macro result.
	m.input = text
	if text != "" {
		m.last = m.expand(m.applyRegex(text, regexCall{placement: regexUser}))
		// Regeneration resumes after user input and before card, world
		// and preset expansion. A failed request publishes neither snapshot.
		m.userState = m.snapshot()
		m.lastUser, m.previousUser = m.last, userAt
		m.messages++
		m.swipe, m.swipes = 0, 1
		in.Messages = append(in.Messages, worldMessage{m.last, m.user})
		chat.Messages = append(chat.Messages, Message{"user", m.last})
	} else if chat.Group == nil && m.generation == "normal" {
		m.generation = "regenerate"
	}
	in.Trigger = m.generation
	// ST eagerly expands these fields in a fixed order, including greetings
	// and fields later omitted by a preset. Their variable writes are visible
	// to world-info scanning. Plain prompts keep late outlet expansion.
	if m.preset != nil {
		m.cardSystem = m.baseField(m.System)
	}
	m.cardExamples = m.baseField(m.Examples)
	in.CharacterDescription = m.baseField(m.Description)
	in.CharacterPersonality = m.baseField(m.Personality)
	in.PersonaDescription = m.baseField(m.persona)
	in.Scenario = m.baseField(m.Scenario)
	if m.preset != nil {
		m.cardAfter = m.baseField(m.After)
	}
	in.CharacterDepthPrompt = m.baseField(m.depth)
	in.CreatorNotes = m.baseField(m.notes)
	m.baseField(m.Greeting)
	for _, greeting := range m.Alternates {
		m.baseField(greeting)
	}
	// Expanding a greeting can write variables even if the text is never sent.
	if first := t[0].Next; first != 0 && chat.Group == nil && t[first].visible() {
		n := t[first]
		before := n.text("mes")
		if expanded := m.expand(before); expanded != before {
			if m.generation != "impersonate" {
				n.Row["mes"] = encoded(expanded)
			}
			chat.Messages[0].Content = expanded
			in.Messages[0].Text = expanded
			if m.messages == 1 {
				m.last = expanded
			}
			if !n.isNarrator() && n.role() == "assistant" && in.AssistantCount == 1 {
				m.lastChar = expanded
			} else if n.role() == "user" && m.messages-in.AssistantCount == 1 {
				m.lastUser = expanded
			}
		}
	}
	if state := t.worldAt(leaf); state != nil {
		in.Metadata = *state
	} else if len(books) == 0 {
		messages, err := m.assemble(chat, in, worldSections{})
		return messages, nil, err
	}
	in.prefetch = m.prefetch
	if len(m.packSources) > 0 {
		in.packSources = m.packSources
		in.packRuntime = t.storyState(leaf)[packRuntimeKey]
		if leaf == 0 && chat.Group == nil {
			in.packRuntime = packWorldHeader(in.packRuntime)
		}
	}
	result, err := in.evaluate(ctx, books)
	if err != nil {
		return nil, nil, err
	}
	// World regexes apply to admitted entries after recursion and budget
	// accounting. Transformed text is never fed back into keyword matching.
	if len(m.regex) > 0 {
		slices.SortStableFunc(result.hits, worldOrder)
		for _, hit := range result.hits {
			if err = ctx.Err(); err != nil {
				return nil, nil, err
			}
			call := regexCall{phase: promptOnly, placement: regexWorld}
			if hit.Position == 4 {
				d := float64(hit.Depth)
				call.depth = &d
			}
			hit.Content = m.applyRegex(hit.Content, call)
		}
	}
	out := result.sections()
	m.outlets = out.outlets
	messages, err := m.assemble(chat, in, out)
	return messages, &result.state, err
}

func messageTime(n node) time.Time {
	if stamp := n.text("send_date"); stamp != "" {
		t, _ := time.Parse(time.RFC3339Nano, stamp)
		return t
	}
	var ms int64
	if raw := n.Row["send_date"]; raw != nil && string(raw) != "null" && json.Unmarshal(raw, &ms) == nil {
		return time.UnixMilli(ms)
	}
	return time.Time{}
}

func (m *macroContext) prompt(chat Chat, in worldInput) []Message {
	original := m.expand("Write {{char}}'s next reply in a roleplay with {{user}}.")
	system := original
	if m.System != "" {
		system = m.evaluate(m.System, false, &original)
	}
	var setup []string
	persona := ""
	if m.injectPersona {
		persona = m.expand(m.persona)
	}
	for _, part := range []string{system, persona, in.CharacterDescription, in.CharacterPersonality, in.Scenario, m.cardExamples} {
		if part != "" {
			setup = append(setup, part)
		}
	}
	messages := []Message{{"system", strings.Join(setup, "\n\n")}}
	messages = append(messages, chat.Messages...)
	if after := m.expand(m.After); after != "" {
		messages = append(messages, Message{"system", after})
	}
	return messages
}
