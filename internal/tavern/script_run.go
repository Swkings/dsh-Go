package tavern

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

type ScriptResult struct {
	Echoes  []string `json:"echoes"`
	Input   *string  `json:"input,omitempty"`
	Changed bool     `json:"changed"`
}

func (l *Library) scriptInput(ctx context.Context, key scriptSelection) (scriptvm.Input, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || ctx.Err() != nil {
		return scriptvm.Input{}, context.Canceled
	}
	if key.reply != "" || key.sent != "" {
		if !l.scriptOffer.matches(key) || l.scriptOffer.claimed {
			return scriptvm.Input{}, errScriptStale
		}
		l.scriptOffer.claimed = true
	}
	s, t, _, err := l.selectedScript(key)
	if err != nil {
		return scriptvm.Input{}, err
	}
	l.stopScriptListener()
	return t.scriptSnapshot(s, key)
}

func (t tree) scriptSnapshot(s Script, key scriptSelection) (scriptvm.Input, error) {
	in, err := t.scriptContext(key)
	return s.withSource(in), err
}

func (s Script) withSource(in scriptvm.Input) scriptvm.Input {
	in.ID, in.Name, in.Content = s.ID, s.Name, s.Content
	in.CharacterName = s.characterName
	// The helper reads the owner's whole declaration. Visibility and button
	// enablement remain independent host-side checks for each press.
	for _, button := range s.Buttons {
		in.Buttons = append(in.Buttons, scriptvm.Button(button))
	}
	return in
}

// Visible history and the initial branch state are shared read-only inputs.
// Each guest receives a serialized copy in its own heap.
func (t tree) scriptContext(key scriptSelection) (scriptvm.Input, error) {
	variables, err := t.scriptVariables()
	if err != nil {
		return scriptvm.Input{}, err
	}
	in := scriptvm.Input{
		Button:          key.button,
		PersonaName:     t[0].prompts().Persona.Name,
		MessageReceived: key.reply != "", MessageSent: key.sent != "",
		Variables: variables, Messages: []scriptvm.Message{},
	}
	for i := t[0].Next; i != 0; i = t[i].Next {
		n := t[i]
		if n.visible() {
			role := n.role()
			// Tavern Helper exposes narration as system even when the prompt
			// and portable message use the assistant role.
			if role != "user" && n.isNarrator() {
				role = "system"
			}
			in.Messages = append(in.Messages, scriptvm.Message{Name: n.text("name"), Role: role, Message: n.text("mes")})
		}
	}
	// The canvas takes the chat ID from the first message, never the header.
	if len(in.Messages) > 0 {
		in.ChatID = key.chat
	}
	return in, nil
}

func (l *Library) RunScript(ctx context.Context, cardID, id, digest, button string) (ScriptResult, error) {
	return l.runScript(ctx, scriptSelection{card: cardID, chat: id, digest: digest, button: button})
}

func (l *Library) runScript(ctx context.Context, key scriptSelection) (ScriptResult, error) {
	in, err := l.scriptInput(ctx, key)
	if err != nil {
		return ScriptResult{}, err
	}
	out, err := scriptvm.Run(ctx, in)
	if err != nil {
		return ScriptResult{}, err
	}
	return l.publishScript(ctx, key, in.Variables, out)
}

// Reopen under lock even for read-only results. A deleted chat, changed
// script, or new branch must not receive a draft from an earlier selection.
func (l *Library) publishScript(ctx context.Context, key scriptSelection, before map[string]any, out scriptvm.Result) (ScriptResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || ctx.Err() != nil {
		return ScriptResult{}, context.Canceled
	}
	_, t, path, err := l.selectedScript(key)
	if err != nil {
		return ScriptResult{}, err
	}
	return t.commitScript(path, before, out)
}

func (t tree) commitScript(path string, before map[string]any, out scriptvm.Result) (ScriptResult, error) {
	changed, err := t.setScriptVariables(before, out.Variables)
	if changed {
		err = t.saveScriptVariables(path)
	}
	if err != nil {
		return ScriptResult{}, err
	}
	if out.Echo == nil {
		out.Echo = []string{}
	}
	return ScriptResult{Echoes: out.Echo, Input: out.Input, Changed: changed}, nil
}
