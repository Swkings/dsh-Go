//go:build darwin && !ios

package desktop

import "testing"

func TestMacClientBundle(t *testing.T) {
	const bundle = "/Applications/DSH Go (Wails).app"
	const executable = bundle + "/Contents/MacOS/dsh-go"
	const id = "io.github.swkings.dshgo"
	if !macClientBundle(executable, bundle, id) {
		t.Fatal("packaged client was not recognized")
	}
	if macClientBundle(executable, bundle, "io.github.ccch1mneyyy.dshgo.desktop") ||
		macClientBundle("/usr/local/bin/dsh-go", bundle, id) ||
		macClientBundle(bundle+"/Contents/Resources/node/bin/node", bundle, id) ||
		macClientBundle("/tmp/Contents/MacOS/dsh-go", "/tmp", id) {
		t.Fatal("a foreign bundle, helper or loose executable was accepted")
	}
}

func TestDesktopLoginItemMac(t *testing.T) {
	on, off := true, false
	enabled := LoginItem{Supported: true, On: true}
	disabled := LoginItem{Supported: true}
	pending := LoginItem{Supported: true, NeedsApproval: true}
	for _, tc := range []struct {
		name          string
		set           *bool
		before, after int
		success       bool
		calls         string
		want          LoginItem
		err           error
	}{
		{"read pending", nil, 2, 2, false, "read", pending, nil},
		{"already on", &on, 1, 1, false, "read", enabled, nil},
		{"already off", &off, 0, 0, false, "read", disabled, nil},
		{"enable", &on, 0, 1, true, "read register read", enabled, nil},
		{"disable", &off, 1, 0, true, "read unregister read", disabled, nil},
		{"approval needed", &on, 0, 2, true, "read register read settings", pending, nil},
		{"approval revoked", &on, 2, 2, false, "read settings", pending, nil},
		{"denied by user", &on, 0, 2, false, "read register read settings", pending, nil},
		{"withdraw pending", &off, 2, 0, true, "read unregister read", disabled, nil},
		{"failed withdrawal", &off, 2, 2, false, "read unregister read", pending, errLoginItem},
		{"failed register", &on, 0, 0, false, "read register read", disabled, errLoginItem},
		{"stale readback", &off, 1, 1, true, "read unregister read", enabled, errLoginItem},
		{"service missing", &on, 3, 3, false, "read", LoginItem{}, errLoginItem},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := ""
			m := macLoginService{
				status: func() int {
					if calls == "" {
						calls = "read"
						return tc.before
					}
					calls += " read"
					return tc.after
				},
				change: func(v bool) bool {
					if v {
						calls += " register"
					} else {
						calls += " unregister"
					}
					return tc.success
				},
				settings: func() { calls += " settings" },
			}
			got, err := m.update(tc.set)
			if got != tc.want || err != tc.err || calls != tc.calls {
				t.Fatal(got, err, calls)
			}
		})
	}
}
