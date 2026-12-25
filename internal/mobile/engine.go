// Package mobile connects the Wails service to the app-private engine.
package mobile

import (
	"encoding/json"
	"errors"
	"fmt"
)

var errUnavailable = errors.New("mobile/unavailable")

type snapshot struct {
	Phase    string `json:"phase"`
	Error    string `json:"error"`
	DSH      string `json:"dsh"`
	Node     string `json:"node"`
	Method   string `json:"method"`
	Phone    string `json:"phone"`
	Current  bool   `json:"current"`
	Direct   bool   `json:"direct"`
	Progress int    `json:"progress"`
	Port     int    `json:"port"`
	Token    string `json:"token"`
}

func decode(data string) (snapshot, error) {
	var state snapshot
	if err := json.Unmarshal([]byte(data), &state); err != nil || state.Phase == "" {
		return snapshot{}, errors.New("mobile/invalid-state")
	}
	return state, nil
}

// Public state is an explicit allowlist. Never return native credentials to the WebView.
func (s snapshot) public() map[string]any {
	return map[string]any{
		"phase": s.Phase, "error": s.Error, "dsh": s.DSH, "node": s.Node,
		"method": s.Method, "current": s.Current, "direct": s.Direct, "progress": s.Progress,
		"phone": s.Phone,
	}
}

func Command(action string) (map[string]any, error) {
	switch action {
	case "status", "install", "start", "direct", "stop", "phone-enable", "phone-stop":
	default:
		return nil, errors.New("mobile/invalid-action")
	}
	state, err := invoke(action)
	if err != nil {
		if action == "status" && errors.Is(err, errUnavailable) {
			return snapshot{Phase: "unavailable"}.public(), nil
		}
		return nil, err
	}
	return state.public(), nil
}

func Credentials() (string, string, error) {
	state, err := invoke("credentials")
	if err != nil {
		return "", "", err
	}
	if state.Phase != "ready" || state.Token == "" || state.Port < 1 || state.Port > 65535 {
		return "", "", errors.New("mobile/not-ready")
	}
	return fmt.Sprintf("http://127.0.0.1:%d", state.Port), state.Token, nil
}
