// Package mobile connects the Wails service to the app-private engine.
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
)

var errUnavailable = errors.New("mobile/unavailable")

type snapshot struct {
	Phase         string `json:"phase"`
	Error         string `json:"error"`
	DSH           string `json:"dsh"`
	Node          string `json:"node"`
	Method        string `json:"method"`
	Phone         string `json:"phone"`
	Current       bool   `json:"current"`
	Direct        bool   `json:"direct"`
	SafeAvailable bool   `json:"safeAvailable"`
	Safe          bool   `json:"safe"`
	Progress      int    `json:"progress"`
	RestartRev    int64  `json:"restartRevision"`
	Port          int    `json:"port"`
	Token         string `json:"token"`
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
	public := map[string]any{
		"phase": s.Phase, "error": s.Error, "dsh": s.DSH, "node": s.Node,
		"method": s.Method, "current": s.Current, "direct": s.Direct, "progress": s.Progress,
		"phone": s.Phone, "safeAvailable": s.SafeAvailable, "safe": s.Safe,
	}
	if s.Phase == "ready" && s.RestartRev > 0 {
		public["restartRevision"] = s.RestartRev
	}
	return public
}

// The native owner compares this launch number under the same lock as stop.
func restartAction(action string) bool {
	id, ok := strings.CutPrefix(action, "restart:")
	if !ok || id == "" || id[0] == '0' {
		return false
	}
	_, err := strconv.ParseUint(id, 10, 63)
	return err == nil
}

// ArkWeb owns an asynchronous engine channel per document. Android and iOS
// keep using their process-wide JNI and Swift entry points.
type Driver func(context.Context, string) (string, error)

func (d Driver) request(ctx context.Context, action string) (snapshot, error) {
	if d == nil {
		return invoke(action)
	}
	data, err := d(ctx, action)
	if err != nil {
		return snapshot{}, err
	}
	return decode(data)
}

func (d Driver) Command(ctx context.Context, action string) (map[string]any, error) {
	switch action {
	case "status", "install", "start", "direct", "stop", "phone-enable", "phone-stop":
	case "safe":
		// Only the Android JNI host can start the bundled rescue profile.
		if runtime.GOOS != "android" || d != nil {
			return nil, errors.New("mobile/invalid-action")
		}
	case "background", "background-enable", "background-disable":
		// Only the embedded ArkWeb host installs a document-scoped driver.
		if d == nil {
			return nil, errors.New("mobile/invalid-action")
		}
		data, err := d(ctx, action)
		if err != nil {
			return nil, err
		}
		return protection(data)
	default:
		if d != nil || (runtime.GOOS != "android" && runtime.GOOS != "ios") || !restartAction(action) {
			return nil, errors.New("mobile/invalid-action")
		}
	}
	state, err := d.request(ctx, action)
	if err != nil {
		if action == "status" && errors.Is(err, errUnavailable) {
			return snapshot{Phase: "unavailable"}.public(), nil
		}
		return nil, err
	}
	if d != nil {
		state.RestartRev = 0
	}
	return state.public(), nil
}

func protection(data string) (map[string]any, error) {
	var s struct {
		Supported, TaskEnabled, TaskActive, CleanupPending bool
		PermissionStatus, Error                            string
	}
	if json.Unmarshal([]byte(data), &s) != nil {
		return nil, errors.New("mobile/invalid-state")
	}
	switch s.PermissionStatus {
	case "eligible", "permission_required", "eligibility_required", "unsupported", "mode_unsupported", "unknown":
	default:
		return nil, errors.New("mobile/invalid-state")
	}
	if s.Error != "" && s.Error != "mobile/ohos-background-storage" {
		s.Error = "mobile/ohos-background"
	}
	return map[string]any{
		"supported": s.Supported, "permissionStatus": s.PermissionStatus, "error": s.Error,
		"taskEnabled": s.TaskEnabled, "taskActive": s.TaskActive, "cleanupPending": s.CleanupPending,
	}, nil
}

func (d Driver) Credentials(ctx context.Context) (string, string, error) {
	state, err := d.request(ctx, "credentials")
	if err != nil {
		return "", "", err
	}
	if state.Phase != "ready" || state.Token == "" || state.Port < 1 || state.Port > 65535 {
		return "", "", errors.New("mobile/not-ready")
	}
	return fmt.Sprintf("http://127.0.0.1:%d", state.Port), state.Token, nil
}
