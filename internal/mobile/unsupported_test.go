//go:build !cgo || (!android && !(ios && mobile_engine))

package mobile

import (
	"errors"
	"testing"
)

func TestRemoteOnlyBuild(t *testing.T) {
	var d Driver
	state, err := d.Command(t.Context(), "status")
	if err != nil || state["phase"] != "unavailable" {
		t.Fatalf("unexpected status: %v", err)
	}
	for _, action := range []string{"install", "start", "direct", "stop", "phone-enable", "phone-stop"} {
		if _, err := d.Command(t.Context(), action); !errors.Is(err, errUnavailable) {
			t.Fatalf("unsupported %v returned %v", action, err)
		}
	}
	if _, _, err := d.Credentials(t.Context()); !errors.Is(err, errUnavailable) {
		t.Fatal("unsupported engine login did not fail")
	}
}
