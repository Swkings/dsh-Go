package tavern

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
)

func (l *Library) SendOnly(cardID, id, text string) (Chat, error) {
	return l.manualMessage(cardID, id, text, false, nil)
}

func (l *Library) Narrate(cardID, id, text string, speaker *string) (Chat, error) {
	return l.manualMessage(cardID, id, text, true, speaker)
}

func (l *Library) manualMessage(cardID, id, text string, narrator bool, speaker *string) (Chat, error) {
	run, err := l.beginModelTurn(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	defer run.end()
	if narrator && speaker == nil {
		var metadata struct {
			Name string `json:"narrator_name"`
		}
		json.Unmarshal(run.t[0].Row["chat_metadata"], &metadata)
		name := cmp.Or(metadata.Name, "System")
		speaker = &name
	}
	ctx := context.Background()
	if err = run.saveMessage(ctx, cardID, "", text, speaker); err != nil {
		return Chat{}, err
	}
	chat, err := run.view(nil)
	if err == nil {
		placement := regexUser
		if narrator {
			placement = regexNarrator
		}
		run.offerScriptEvent(ctx, &chat, placement)
	}
	return chat, err
}

// A group also commits input independently, before any actor takes a turn.
func (run *modelTurn) saveMessage(ctx context.Context, actor, model, text string, narrator *string) error {
	m, globals, err := run.macros(actor)
	if err != nil {
		return err
	}
	m.model, m.input = model, text
	m.history(run.t, run.t.chat(run.id))
	var row fields
	if narrator != nil {
		row = messageRow(*narrator, m.expand(trimWorldSpace(text)), false)
		row["extra"] = encoded(fields{"type": encoded("narrator")})
	} else {
		content := m.expand(m.applyRegex(text, regexCall{placement: regexUser}))
		row = messageRow(m.user, content, true)
	}
	run.parent = run.t.append(run.parent, row)
	run.t[run.parent].Narrator = narrator != nil
	if err = run.t[run.parent].putMacroState(m.snapshot()); err != nil {
		return err
	}
	run.lib.mu.Lock()
	defer run.lib.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = run.packs.check(run.lib); err != nil {
		return err
	}
	// Manual preparation writes globals even when the subsequent node save fails.
	if _, err = run.lib.saveGlobals(globals, m.global); err != nil {
		return err
	}
	return save(run.path, encoded(run.t))
}

func (run *modelTurn) speaker(target int, main, helper Channel) (string, Channel, error) {
	if run.group == nil {
		return run.host, main, nil
	}
	actor := run.t[target].SpeakerID
	member, err := run.group.speaker(actor)
	if err != nil {
		return "", Channel{}, err
	}
	return actor, member.channel(main, helper), nil
}

func (l *Library) ContinueReply(ctx context.Context, cardID, id string, target int, channel, helper Channel, emit func(string)) (Chat, error) {
	run, err := l.beginModelTurn(cardID, id)
	if err != nil {
		return Chat{}, err
	}
	defer run.end()
	t := run.t
	if target < 1 || target >= len(t) || !t[target].visible() || t[target].placement() != regexAI {
		return Chat{}, errNode
	}
	actor, speaker, err := run.speaker(target, channel, helper)
	if err != nil {
		return Chat{}, err
	}
	defer run.excludeContinuationUsage(target)()
	// Stop the selected path at the target, retaining its children as choices.
	// This private tree only replaces the saved selection on success.
	run.parent = target
	t[target].Next = 0
	for i := target; i != 0; i = t[i].Parent {
		t[t[i].Parent].Next = i
	}
	run.captureDirector(channel, helper, "continue")
	return run.generate(ctx, actor, "", "continue", speaker, emit)
}

func (l *Library) Impersonate(ctx context.Context, cardID, id string, channel Channel, emit func(string)) (string, error) {
	run, err := l.beginModelTurn(cardID, id)
	if err != nil {
		return "", err
	}
	defer run.end()
	if run.group != nil {
		return "", errors.New("tavern/group-impersonate-unsupported")
	}
	if err = run.loadTurnBooks(); err != nil {
		return "", err
	}
	turn, err := run.request(ctx, cardID, "", "impersonate", channel, emit)
	if err != nil {
		return "", err
	}
	turn.last, turn.lastUser = turn.text, turn.text
	turn.messages++
	draft := turn.applyRegex(turn.text, regexCall{placement: regexUser})
	// The temporary user line never enters the tree. Only its effects persist.
	leaf := &run.t[run.parent]
	leaf.World = turn.state
	if run.parent != 0 {
		if err = leaf.putMacroState(turn.snapshot()); err != nil {
			return "", err
		}
	} else if state := turn.snapshot(); state != nil {
		var meta fields
		if raw := leaf.Row["chat_metadata"]; raw != nil && string(raw) != "null" {
			if err = json.Unmarshal(raw, &meta); err != nil {
				return "", err
			}
		}
		if meta == nil {
			meta = fields{}
		}
		meta["variables"] = state["variables"]
		meta["chat_id_hash"] = state["stChatIdHash"]
		leaf.Row["chat_metadata"] = encoded(meta)
	}
	if err = turn.state.publishPack(leaf, run.parent == 0); err != nil {
		return "", err
	}
	if err = run.commit(ctx, turn.before, turn.global); err != nil {
		return "", err
	}
	return draft, nil
}
