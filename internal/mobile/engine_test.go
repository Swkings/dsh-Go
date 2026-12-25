package mobile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStateDoesNotExposeLaunchCredentials(t *testing.T) {
	state, err := decode(`{"phase":"ready","method":"direct","port":3080,"token":"example","extra":"example"}`)
	if err != nil || state.Phase != "ready" || state.Method != "direct" {
		t.Fatal("lost native state")
	}
	public, err := json.Marshal(state.public())
	if err != nil || strings.Contains(string(public), "example") || strings.Contains(string(public), "3080") {
		t.Fatal("private fields escaped the native boundary")
	}
	if _, err := Command("credentials"); err == nil || err.Error() != "mobile/invalid-action" {
		t.Fatal("public command accepted a private action")
	}
}

func TestInterruptedNativeResponseReturnsStableError(t *testing.T) {
	if _, err := decode(`{"token":"example"`); err == nil || err.Error() != "mobile/invalid-state" {
		t.Fatal("unexpected response error")
	}
}
