package desktop

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Swkings/dsh-Go/internal/vault"
)

func TestSSHPreferencesMatchDartAndExcludeSecrets(t *testing.T) {
	data := `[{"id":"row","name":"Home","host":"::1","port":2222,"user":"demo","password":"ignored","launchCommand":"ignored","hostKeyFingerprint":"ignored"},{"id":"duplicate","host":"::1","port":2222,"user":"demo"},{"id":"two","host":"example.test","port":0,"user":"ops"},{"host":"invalid","user":"ignored"}]`
	prefs, _ := json.Marshal(map[string]any{"flutter.remote_ssh_hosts": data})
	xml := `<map><string name="unrelated">ignored</string><string name="flutter.remote_ssh_hosts">` + data + `</string></map>`
	for _, raw := range []string{data, string(prefs), xml, `{"remote_ssh_hosts":` + data + `}`} {
		rows, err := legacyHosts([]byte(raw))
		if err != nil || len(rows) != 2 ||
			rows[0] != (SSHProfile{Name: "Home", Address: "[::1]:2222", User: "demo"}) ||
			rows[1] != (SSHProfile{Name: "example.test", Address: "example.test:22", User: "ops"}) {
			t.Fatal("unexpected legacy profile projection")
		}
	}
	for _, invalid := range []string{"", "{}", "<map/>", "[null]", `[{"id":"a","user":"demo","host":"user:pass@example.test"}]`} {
		if _, err := legacyHosts([]byte(invalid)); !errors.Is(err, invalidHosts) {
			t.Fatal("invalid profile accepted")
		}
	}
}

func TestSSHProfileTrustAndRemoval(t *testing.T) {
	const addr, user = "host.test:22", "test"
	store := new(memoryStore)
	s := &Service{sshStore: store}
	if !errors.Is(s.SaveSSHProfile("home", addr, user, "unseen"), changedSSH) {
		t.Fatal("unseen pin accepted")
	}
	s.pendingSSH = SSHProfile{Address: addr, User: user, Fingerprint: "presented"}
	if !errors.Is(s.SaveSSHProfile("home", addr, "other", "presented"), changedSSH) {
		t.Fatal("wrong identity accepted")
	}
	if err := s.SaveSSHProfile("home", addr, user, "presented"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSSHProfile("renamed", addr, user, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveSSHProfile("second", addr, "other", ""); err != nil {
		t.Fatal(err)
	}
	again := &Service{sshStore: store}
	rows, err := again.SSHProfiles()
	if err != nil || len(rows) != 2 || rows[0].Name != "renamed" || rows[0].Fingerprint != "presented" || rows[1].Fingerprint != "" {
		t.Fatal("profile edit changed the wrong fields")
	}
	store.locked = true
	if !errors.Is(again.ForgetSSHProfile(addr, "other"), vault.ErrUnavailable) {
		t.Fatal("vault failure ignored")
	}
	store.locked = false
	if err := again.ForgetSSHProfile(addr, "other"); err != nil {
		t.Fatal(err)
	}
	if err := again.ForgetSSHProfile(addr, user); err != nil || store.data != nil {
		t.Fatal("last profile remained")
	}
}
