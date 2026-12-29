package tavern

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"

	"github.com/Swkings/dsh-Go/internal/tavern/scriptvm"
)

type ScriptPanel struct {
	PanelID string         `json:"panelId"`
	Receipt string         `json:"receipt"`
	Buttons []ScriptButton `json:"buttons"`
	Result  ScriptResult   `json:"result"`
}

var errScriptPanelGroup = errors.New("tavern/script-panel-group")

// The UI knows the panel ID before startup, so closing can cancel even its
// first call. Only the server-issued receipt permits one more button press.
type activeScriptPanel struct {
	id, receipt string
	key         scriptSelection
	allowed     map[string]bool
	vm          *scriptvm.Panel
	cancel      context.CancelFunc
}

func (l *Library) clearScriptContext() {
	l.scriptOffer = nil
	l.stopScriptListener()
	l.stopScriptPanel()
}

// The owner of an in-flight call releases its module after cancellation.
// No idle interpreter is left behind after the panel closes.
func (l *Library) stopScriptPanel() {
	p := l.panel
	if p == nil {
		return
	}
	l.panel = nil
	if p.cancel != nil {
		p.cancel()
	} else if p.vm != nil {
		p.vm.Close()
	}
}

func (l *Library) CloseScriptPanel(panelID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.panel != nil && l.panel.id == panelID {
		l.stopScriptPanel()
	}
	return nil
}

func (l *Library) StartScriptPanel(ctx context.Context, cardID, id, digest, panelID string) (ScriptPanel, error) {
	if panelID == "" {
		return ScriptPanel{}, errScriptStale
	}
	return l.runScriptPanel(ctx, panelID, "", scriptSelection{card: cardID, chat: id, digest: digest})
}

func (l *Library) PressScriptPanel(ctx context.Context, panelID, receipt, button string) (ScriptPanel, error) {
	if receipt == "" || button == "" {
		return ScriptPanel{}, errScriptStale
	}
	return l.runScriptPanel(ctx, panelID, receipt, scriptSelection{button: button})
}

func (l *Library) beginScriptPanel(panelID, receipt string, key scriptSelection, cancel context.CancelFunc) (*activeScriptPanel, scriptvm.Input, []string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, scriptvm.Input{}, nil, context.Canceled
	}
	p := l.panel
	if receipt == "" {
		if p != nil && p.id == panelID {
			return nil, scriptvm.Input{}, nil, errScriptStale
		}
		l.stopScriptPanel()
		l.stopScriptListener()
		p = &activeScriptPanel{id: panelID, key: key}
	} else {
		if p == nil || p.id != panelID || p.receipt != receipt || !p.allowed[key.button] {
			return nil, scriptvm.Input{}, nil, errScriptStale
		}
		if p.cancel != nil {
			return nil, scriptvm.Input{}, nil, errShelfBusy
		}
		p.key.button = key.button
	}
	s, t, _, err := l.selectedScript(p.key)
	if err != nil {
		l.stopScriptPanel()
		return nil, scriptvm.Input{}, nil, err
	}
	if t[0].Group != nil {
		return nil, scriptvm.Input{}, nil, errScriptPanelGroup
	}
	in, err := t.scriptSnapshot(s, p.key)
	if err != nil {
		l.stopScriptPanel()
		return nil, scriptvm.Input{}, nil, err
	}
	var buttons []string
	if receipt == "" {
		for _, b := range s.Buttons {
			if s.ButtonsEnabled && b.Visible && b.Name != "" {
				buttons = append(buttons, b.Name)
			}
		}
		if len(buttons) == 0 {
			return nil, scriptvm.Input{}, nil, errScriptStale
		}
	}
	p.cancel = cancel
	l.panel = p
	return p, in, buttons, nil
}

func (l *Library) runScriptPanel(ctx context.Context, panelID, receipt string, key scriptSelection) (ScriptPanel, error) {
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	p, in, buttons, err := l.beginScriptPanel(panelID, receipt, key, cancel)
	if err != nil {
		return ScriptPanel{}, err
	}
	vm := p.vm
	var out scriptvm.Result
	if vm == nil {
		vm, out, err = scriptvm.StartPanel(run, in, buttons)
	} else {
		out, err = vm.Press(run, key.button)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if l.panel != p {
		if vm != nil {
			vm.Close()
		}
		return ScriptPanel{}, errScriptStale
	}
	p.vm, p.cancel = vm, nil
	if err == nil {
		err = run.Err()
	}
	var response ScriptPanel
	if err == nil {
		response, err = l.finishScriptPanel(p, in.Variables, out)
	}
	if len(response.Buttons) == 0 {
		l.stopScriptPanel()
	}
	return response, err
}

func (l *Library) finishScriptPanel(p *activeScriptPanel, before map[string]any, out scriptvm.Result) (ScriptPanel, error) {
	s, t, path, err := l.selectedScript(p.key)
	if err != nil {
		return ScriptPanel{}, err
	}
	result, err := t.commitScript(path, before, out)
	if err != nil {
		return ScriptPanel{}, err
	}
	if result.Changed {
		// Only this call's own committed write may advance the reviewed digest.
		p.key.digest = s.digest(p.key.card, p.key.chat, sha256.Sum256(encoded(t)))
	}
	// Guest output can narrow the owner's declared controls but can never
	// introduce a new button, change its visibility or target another owner.
	listening := map[string]bool{}
	for _, name := range out.Listening {
		listening[name] = true
	}
	view := ScriptPanel{PanelID: p.id, Buttons: []ScriptButton{}, Result: result}
	p.allowed = map[string]bool{}
	for _, b := range s.Buttons {
		if s.ButtonsEnabled && b.Visible && b.Name != "" && listening[b.Name] && !p.allowed[b.Name] {
			p.allowed[b.Name] = true
			view.Buttons = append(view.Buttons, b)
		}
	}
	if len(view.Buttons) != 0 {
		p.receipt = rand.Text()
		view.Receipt = p.receipt
	}
	return view, nil
}
