package mobile

import (
	"context"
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
	if _, err := Driver(nil).Command(t.Context(), "credentials"); err == nil || err.Error() != "mobile/invalid-action" {
		t.Fatal("public command accepted a private action")
	}
}

func TestSafeModeNativeState(t *testing.T) {
	state, err := decode(`{"phase":"ready","method":"proot","safeAvailable":true,"safe":true,"extra":"private"}`)
	if err != nil {
		t.Fatal(err)
	}
	visible := state.public()
	if visible["safeAvailable"] != true || visible["safe"] != true || visible["extra"] != nil {
		t.Fatal("unexpected rescue profile state")
	}
	legacy, err := decode(`{"phase":"idle","current":true}`)
	if err != nil || legacy.SafeAvailable || legacy.Safe {
		t.Fatal("legacy host advertised safe mode")
	}
}

func TestSafeModeCannotReachArkWeb(t *testing.T) {
	driver := Driver(func(context.Context, string) (string, error) {
		t.Fatal("Android recovery command reached the document-scoped driver")
		return "", nil
	})
	if _, err := driver.Command(t.Context(), "safe"); err == nil || err.Error() != "mobile/invalid-action" {
		t.Fatal("expected Android-only command rejection")
	}
}

func TestInterruptedNativeResponseReturnsStableError(t *testing.T) {
	if _, err := decode(`{"token":"example"`); err == nil || err.Error() != "mobile/invalid-state" {
		t.Fatal("unexpected response error")
	}
}

func TestNativeDriverKeepsCredentialsPrivate(t *testing.T) {
	var calls []string
	driver := Driver(func(ctx context.Context, action string) (string, error) {
		calls = append(calls, action)
		return `{"phase":"ready","port":8081,"token":"sample"}`, ctx.Err()
	})
	status, err := driver.Command(t.Context(), "status")
	if err != nil || status["phase"] != "ready" || status["port"] != nil || status["token"] != nil {
		t.Fatal("unexpected public engine state")
	}
	base, token, err := driver.Credentials(t.Context())
	if err != nil || base != "http://127.0.0.1:8081" || token != "sample" {
		t.Fatal("native loopback credentials missing")
	}
	if _, err := driver.Command(t.Context(), "credentials"); err == nil || strings.Join(calls, ",") != "status,credentials" {
		t.Fatal("private command reached driver")
	}
}

func TestBackgroundProtectionIsEmbeddedOnly(t *testing.T) {
	for _, action := range []string{"background", "background-enable", "background-disable"} {
		if _, err := Driver(nil).Command(t.Context(), action); err == nil || err.Error() != "mobile/invalid-action" {
			t.Fatal("background commands must not reach the process-wide mobile driver")
		}
		driver := Driver(func(ctx context.Context, got string) (string, error) {
			if got != action {
				t.Fatal("unexpected native action")
			}
			return `{"supported":true,"permissionStatus":"eligible","taskEnabled":true,"taskActive":false,"cleanupPending":true,"error":"private","extra":"private"}`, ctx.Err()
		})
		result, err := driver.Command(t.Context(), action)
		if err != nil || result["permissionStatus"] != "eligible" || result["supported"] != true ||
			result["taskEnabled"] != true || result["taskActive"] != false || result["cleanupPending"] != true ||
			result["error"] != "mobile/ohos-background" || len(result) != 6 {
			t.Fatal("invalid public background state")
		}
	}
	for _, bad := range []string{`{}`, `{"permissionStatus":"private"}`, `{"permissionStatus":"eligible","taskActive":1}`} {
		if _, err := protection(bad); err == nil || err.Error() != "mobile/invalid-state" {
			t.Fatal("invalid protection state accepted")
		}
	}
}

func TestRestartOnlyForCurrentNativeEngine(t *testing.T) {
	for _, invalid := range []string{
		"restart", "restart:", "restart:0", "restart:01", "restart:+1", "restart:-1",
		"restart:1\x00", "restart:9223372036854775808", "credentials:1",
	} {
		if restartAction(invalid) {
			t.Fatalf("accepted %q", invalid)
		}
	}
	if !restartAction("restart:123") {
		t.Fatal("rejected launch number")
	}
	for _, test := range []struct {
		raw  string
		want any
	}{
		{`{"phase":"ready","restartRevision":123}`, int64(123)},
		{`{"phase":"ready"}`, nil},
		{`{"phase":"stopping","restartRevision":123}`, nil},
	} {
		state, err := decode(test.raw)
		if err != nil || state.public()["restartRevision"] != test.want {
			t.Fatal("unexpected restart capability")
		}
	}
	driver := Driver(func(_ context.Context, action string) (string, error) {
		if action != "status" {
			t.Fatal("restart reached ArkWeb")
		}
		return `{"phase":"ready","restartRevision":1}`, nil
	})
	if status, err := driver.Command(t.Context(), "status"); err != nil || status["restartRevision"] != nil {
		t.Fatal("restart advertised on ArkWeb")
	}
	if _, err := driver.Command(t.Context(), "restart:1"); err == nil || err.Error() != "mobile/invalid-action" {
		t.Fatal("expected ArkWeb rejection")
	}
}
