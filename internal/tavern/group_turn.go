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
	return l.groupSend(ctx, cardID, id, text, speakerID, channel, helper, emit, nil)
}

func (l *Library) groupSend(ctx context.Context, cardID, id, text, speakerID string, channel, helper Channel, emit func(GroupProgress), scripts *groupScripts) (chat Chat, err error) {
	run, err := l.beginModelTurn(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	defer run.end()
	if run.group == nil {
		return Chat{}, errNoGroup
	}
	if scripts != nil {
		scripts.attach(run)
		defer func() {
			scripts.finish(l, err)
		}()
	}
	run.captureDirector(channel, helper, "normal")
	plan, err := run.group.plan(run.t, run.parent, text, speakerID, rand.Float64)
	if err != nil {
		return Chat{}, err
	}
	if text != "" {
		actor, model := cardID, channel.Model
		if len(plan) > 0 {
			actor, model = plan[0].CharacterID, plan[0].channel(channel, helper).Model
		}
		if err := run.saveMessage(ctx, actor, model, text, nil); err != nil {
			return Chat{}, err
		}
		if scripts != nil {
			scripts.deliver(ctx, run, regexUser)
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
		run.more = i+1 < len(plan)
		regex, err = run.reply(ctx, card.ID, "", "normal", m.channel(channel, helper), func(delta string) {
			chunk := progress
			chunk.Delta = delta
			emit(chunk)
		})
		if err != nil {
			return Chat{}, err
		}
		if scripts != nil {
			scripts.deliver(ctx, run, regexAI)
		}
		progress.Completed++
		emit(progress)
	}
	if err := ctx.Err(); err != nil {
		return Chat{}, err
	}
	chat, err = run.view(regex)
	if err == nil && scripts == nil {
		// Manual review always names the visible last write. A turn with no
		// speakers and no new user line must not reissue an older receipt.
		if len(plan) != 0 {
			run.offerScriptEvent(ctx, &chat, regexAI)
		} else if text != "" {
			run.offerScriptEvent(ctx, &chat, regexUser)
		}
	}
	return chat, err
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
	if err != nil {
		return err
	}
	// worldExecutionEntries groups by source. Within each group linked and embedded
	// books retain priority over the newly bound resources.
	run.books, err = mergePackBooks(append(run.books, books...), run.packs.books)
	return err
}
