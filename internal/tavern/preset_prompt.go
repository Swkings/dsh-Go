package tavern

import (
	"cmp"
	"slices"
	"strings"
)

func promptCost(message Message) int {
	if message.Content == "" {
		return 0
	}
	return estimateWorldTokens(message.Role+"\n\n"+message.Content) + 2
}

// Charge fixed prompts first, then a contiguous suffix of history. Example
// blocks use only the leftover space and cannot evict a more recent turn.
func (m *macroContext) assemble(chat Chat, in worldInput, out worldSections) ([]Message, error) {
	chat.Messages = slices.Clone(chat.Messages)
	for i, b := range chat.Branches {
		if b.Narrator {
			chat.Messages[i].Role = "system"
		}
	}
	if len(m.regex) > 0 {
		for i, row := range chat.Messages {
			depth := float64(len(chat.Messages) - i - 1)
			call := regexCall{phase: promptOnly, placement: regexAI, depth: &depth}
			if row.Role == "user" {
				call.placement = regexUser
			} else if row.Role == "system" {
				call.placement = regexNarrator
			}
			chat.Messages[i].Content = m.applyRegex(row.Content, call)
		}
	}
	p := m.preset
	nudge := Message{Role: "system"}
	if chat.Group != nil {
		for i, row := range chat.Messages {
			if speaker := chat.Branches[i].Speaker; row.Role == "assistant" && speaker != "" && speaker != m.user {
				chat.Messages[i].Content = speaker + ": " + row.Content
			}
		}
		raw := defaultGroupNudge
		if p != nil {
			raw = p.GroupNudge
		}
		nudge.Content = m.expand(raw)
	}
	var tail []Message
	if nudge.Content != "" {
		tail = append(tail, nudge)
	}
	actions := p.actions()
	switch m.generation {
	case "continue":
		// Reserve the target and control text as a unit, outside trimmable history.
		last := len(chat.Messages) - 1
		target := chat.Messages[last]
		chat.Messages = chat.Messages[:last]
		if !actions.Prefill {
			target.Content = m.expand(target.Content)
		}
		tail = append(tail, target)
		if !actions.Prefill {
			cycle := m.last + m.postfix(m.last)
			raw := strings.ReplaceAll(actions.ContinueNudge, "{{lastChatMessage}}", trimWorldSpace(cycle))
			if prompt := m.expand(raw); prompt != "" && cycle != "" {
				tail = append(tail, Message{"system", prompt})
			}
		}
	case "impersonate":
		if prompt := m.expand(actions.Impersonation); prompt != "" {
			tail = append(tail, Message{"system", prompt})
		}
	}
	var extensions []promptSlot
	if m.beat != "" {
		extensions = append(extensions, promptSlot{Role: "system", Content: m.beat, Depth: 1, Order: 100, literal: &literalPrompt{optional: true}})
	}
	if m.stateTurn != nil {
		extensions = append(extensions, m.stateTurn.slots...)
	}
	if p == nil {
		for _, slot := range extensions {
			role := 0
			switch slot.Role {
			case "user":
				role = 1
			case "assistant":
				role = 2
			}
			out.depths = append(out.depths, worldDepth{Depth: slot.Depth, Role: role, Entries: []string{slot.Content}})
			slot.literal.sent = true
		}
		messages := out.insert(m.prompt(chat, in), len(chat.Messages))
		return append(messages, tail...), nil
	}
	newChat := p.NewChat
	if chat.Group != nil {
		newChat = p.NewGroup
	}
	remaining := p.Context - p.Response - 3
	if m.stateTurn.hasSession() && m.stateTurn.session.plan.tool != nil {
		tools, _ := directJSON(storyObject{"tools": []any{m.stateTurn.session.plan.tool}})
		remaining -= promptCost(Message{"user", tools})
	}
	for _, fixed := range tail {
		remaining -= promptCost(fixed)
	}
	parts := make([][]Message, len(p.Slots))
	var depths []promptSlot
	history, examples := -1, -1
	for i, slot := range p.Slots {
		if len(slot.Triggers) > 0 && !slices.Contains(slot.Triggers, m.generation) {
			continue
		}
		switch slot.ID {
		case "chatHistory":
			history = i
			slot.Content = m.expand(newChat)
			slot.Role = "system"
		case "dialogueExamples":
			examples = i
			continue
		default:
			slot.Content = m.slotText(slot, in, out)
		}
		if slot.Content == "" {
			continue
		}
		if slot.Depth >= 0 {
			depths = append(depths, slot)
			continue
		}
		message := Message{slot.Role, slot.Content}
		remaining -= promptCost(message)
		parts[i] = []Message{message}
	}
	if remaining < 0 {
		return nil, errPromptBudget
	}
	var rows []Message
	var literal map[int]*literalPrompt
	start := 0
	allowOptional := true
	if history >= 0 {
		for _, group := range out.depths {
			role := "system"
			if group.Role == 1 {
				role = "user"
			} else if group.Role == 2 {
				role = "assistant"
			}
			depths = append(depths, promptSlot{Depth: group.Depth, Role: role, Content: strings.Join(group.Entries, "\n"), Order: 100})
		}
		rows, literal = injectDepth(chat.Messages, append(depths, extensions...))
		rows = slices.Clone(rows)
		start = len(rows)
		for start > 0 {
			index := start - 1
			if ext := literal[index]; ext == nil {
				rows[index].Content = m.expand(rows[index].Content)
			} else if ext.optional {
				start--
				continue
			}
			cost := promptCost(rows[index])
			if cost > remaining {
				allowOptional = false
				break
			}
			remaining -= cost
			start--
		}
	}
	if examples >= 0 {
		prefix := Message{"system", m.expand(p.NewExample)}
		sources := slices.Clone(out.positions[5])
		sources = append(sources, m.cardExamples)
		sources = append(sources, out.positions[6]...)
		// Go's plain message model keeps the speaker prefix in each example.
		for _, example := range sources {
			for _, block := range macroExample.Split(example, -1) {
				body := Message{"system", trimWorldSpace(block)}
				cost := promptCost(prefix) + promptCost(body)
				if body.Content == "" {
					continue
				}
				if cost <= remaining {
					remaining -= cost
					parts[examples] = append(parts[examples], prefix, body)
				} else {
					allowOptional = false
				}
			}
		}
	}
	// The director beat and pending rule prompts yield to history and
	// examples. An omitted row must remain pending for the next turn.
	for i := start; i < len(rows); i++ {
		row := rows[i]
		if ext := literal[i]; ext != nil {
			if ext.optional {
				cost := promptCost(row)
				if !allowOptional || cost > remaining {
					continue
				}
				remaining -= cost
			}
			ext.sent = true
		}
		parts[history] = append(parts[history], row)
	}
	var result []Message
	merge := false
	for i, part := range parts {
		for j, message := range part {
			if message.Content == "" {
				continue
			}
			protected := i == examples || i == history && j == 0 && newChat != ""
			canMerge := p.Squash && !protected && message.Role == "system"
			if merge && canMerge {
				result[len(result)-1].Content += "\n" + message.Content
			} else {
				result = append(result, message)
			}
			merge = canMerge
		}
	}
	return append(result, tail...), nil
}

func (m *macroContext) postfix(prefix string) string {
	if strings.HasSuffix(prefix, " ") {
		return ""
	}
	return m.preset.actions().Postfix
}

func (m *macroContext) slotText(slot promptSlot, in worldInput, out worldSections) string {
	p := m.preset
	switch slot.ID {
	case "main", "jailbreak":
		original := m.expand(slot.Content)
		override := m.cardSystem
		if slot.ID == "jailbreak" {
			override = m.cardAfter
		}
		if !slot.Forbid && override != "" {
			return m.evaluate(override, false, &original)
		}
		return original
	case "worldInfoBefore", "worldInfoAfter":
		index := 0
		if slot.ID == "worldInfoAfter" {
			index = 1
		}
		text := strings.Join(out.positions[index], "\n")
		if text != "" && strings.TrimSpace(p.World) != "" {
			text = m.expand(strings.ReplaceAll(p.World, "{0}", text))
		}
		return text
	case "personaDescription":
		if m.injectPersona {
			return m.expand(m.persona)
		}
		return ""
	case "charDescription":
		return in.CharacterDescription
	case "charPersonality":
		if in.CharacterPersonality != "" && p.Personality != "" {
			return m.expand(p.Personality)
		}
		return in.CharacterPersonality
	case "scenario":
		if in.Scenario != "" && p.Scenario != "" {
			return m.expand(p.Scenario)
		}
		return in.Scenario
	}
	return m.expand(slot.Content)
}

// ST injects into reversed history. In chronological order higher depths
// come first, followed by lower order values and assistant/user/system.
func injectDepth(history []Message, slots []promptSlot) ([]Message, map[int]*literalPrompt) {
	if len(slots) == 0 {
		return history, nil
	}
	roles := []string{"assistant", "user", "system"}
	slices.SortStableFunc(slots, func(a, b promptSlot) int {
		return cmp.Or(cmp.Compare(b.Depth, a.Depth), cmp.Compare(a.Order, b.Order), cmp.Compare(slices.Index(roles, a.Role), slices.Index(roles, b.Role)))
	})
	out := make([]Message, 0, len(history)+len(slots))
	literal := map[int]*literalPrompt{}
	start := 0
	for i := 0; i < len(slots); {
		slot := slots[i]
		pos := min(len(history), max(0, len(history)-slot.Depth))
		out = append(out, history[start:pos]...)
		start = pos
		if slot.literal != nil {
			literal[len(out)] = slot.literal
			out = append(out, Message{slot.Role, slot.Content})
			i++
			continue
		}
		text := []string{slot.Content}
		i++
		for i < len(slots) && slots[i].literal == nil && slot.Depth == slots[i].Depth && slot.Role == slots[i].Role && slot.Order == slots[i].Order {
			text = append(text, slots[i].Content)
			i++
		}
		out = append(out, Message{slot.Role, trimWorldSpace(strings.Join(text, "\n"))})
	}
	return append(out, history[start:]...), literal
}
