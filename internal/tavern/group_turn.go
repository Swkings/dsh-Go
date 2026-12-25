package tavern

import (
	"cmp"
	"context"
	"math/rand/v2"
	"slices"
	"strings"
)

type GroupProgress struct {
	CharacterID string `json:"characterId"`
	Name        string `json:"name"`
	Delta       string `json:"delta"`
	Completed   int    `json:"completed"`
	Total       int    `json:"total"`
	UserSaved   bool   `json:"userSaved"`
}

func (m GroupMember) channel(main, helper Channel) Channel {
	if m.ModelRole == "helper" && strings.TrimSpace(helper.Model) != "" {
		return helper
	}
	return main
}

func (l *Library) GroupRegenerate(ctx context.Context, cardID, id string, target int, channel, helper Channel, emit func(string)) (Chat, error) {
	return l.regenerate(ctx, cardID, id, target, channel, helper, true, emit)
}

func (l *Library) GroupSend(ctx context.Context, cardID, id, text, speakerID string, channel, helper Channel, emit func(GroupProgress)) (Chat, error) {
	run, err := l.beginModelTurn(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	defer run.end()
	if run.group == nil {
		return Chat{}, errNoGroup
	}
	plan, err := run.group.plan(run.t, run.parent, text, speakerID, rand.Float64)
	if err != nil {
		return Chat{}, err
	}
	if text != "" {
		actor, model := cardID, channel.Model
		if len(plan) > 0 {
			actor, model = plan[0].CharacterID, plan[0].channel(channel, helper).Model
		}
		if err := run.saveUser(ctx, actor, model, text); err != nil {
			return Chat{}, err
		}
	}
	var regex regexSet
	for i, m := range plan {
		if err := ctx.Err(); err != nil {
			return Chat{}, err
		}
		card := run.group.cards[m.CharacterID]
		progress := GroupProgress{
			CharacterID: card.ID, Name: cmp.Or(card.Nickname, card.Name),
			Completed: i, Total: len(plan), UserSaved: text != "",
		}
		emit(progress)
		if i == 0 {
			if err = run.loadTurnBooks(); err != nil {
				return Chat{}, err
			}
		}
		regex, err = run.reply(ctx, card.ID, "", false, m.channel(channel, helper), func(delta string) {
			chunk := progress
			chunk.Delta = delta
			emit(chunk)
		})
		if err != nil {
			return Chat{}, err
		}
		progress.Completed++
		emit(progress)
	}
	return l.displayChat(cardID, id, run.t, regex)
}

// A group commits input independently. Each following actor sees the durable
// path and the preceding actor's variable snapshot, even after a later failure.
func (run *modelTurn) saveUser(ctx context.Context, actor, model, text string) error {
	m, globals, err := run.macros(actor)
	if err != nil {
		return err
	}
	m.model, m.input = model, text
	m.history(run.t, run.t.chat(run.id))
	content := m.expand(m.applyRegex(text, regexCall{placement: regexUser}))
	run.parent = run.t.append(run.parent, messageRow(m.user, content, true))
	if err = run.t[run.parent].putMacroState(m.snapshot()); err != nil {
		return err
	}
	return run.commit(ctx, globals, m.global)
}

func (run *modelTurn) loadTurnBooks() error {
	header := run.t[0]
	if run.group != nil && slices.Contains(activeBooks(run.t), embeddedBook) {
		// Muting excludes a speaker from the plan, not their lore from the scene.
		for _, member := range run.group.Members {
			if run.group.cards[member.CharacterID].ID == "" {
				continue
			}
			_, books, err := run.lib.loadBooks(member.CharacterID, tree{{}}, false)
			if err != nil {
				return err
			}
			run.books = append(run.books, books...)
		}
		ids := slices.DeleteFunc(slices.Clone(activeBooks(run.t)), func(id string) bool { return id == embeddedBook })
		header.Books = &ids
	}
	_, books, err := run.lib.loadBooks(run.host, tree{header}, false)
	run.books = append(run.books, books...)
	return err
}
