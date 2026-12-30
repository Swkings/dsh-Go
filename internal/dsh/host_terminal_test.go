package dsh

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/remote"
)

func TestSessionPTYUnsupported(t *testing.T) {
	const absent = `{"v":1,"shell":{"pty":"unsupported"}}`
	for _, tc := range []struct {
		name string
		body string
		want bool
	}{
		{"virtual", absent, true},
		{"paired-virtual", absent, true},
		{"paired-system", `{"v":1,"shell":{"pty":"supported"}}`, false},
		{"system", `{"v":1,"shell":{"pty":"supported"}}`, false},
		{"unknown", `{"v":1,"shell":{"pty":"unknown"}}`, false},
		{"missing", `{"v":1,"shell":{"kind":"none"}}`, false},
		{"future", `{"v":2,"shell":{"pty":"unsupported"}}`, false},
		{"decimal", `{"v":1.0,"shell":{"pty":"unsupported"}}`, false},
		{"other-field", `{"v":1,"shell":{"PTY":"unsupported"}}`, false},
		{"malformed", absent + "!", false},
		{"large", absent + strings.Repeat(" ", 128<<10), false},
		{"legacy", absent, false},
		{"wrong-type", absent, false},
		{"redirect", absent, false},
		{"tunnel", absent, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.name == "tunnel" || r.Method != http.MethodGet || r.URL.Path != "/dsh-go/v1/runtime-capabilities" {
					t.Error("unexpected runtime probe")
					return
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				switch tc.name {
				case "legacy":
					w.WriteHeader(http.StatusNotFound)
				case "wrong-type":
					w.Header().Set("Content-Type", "text/plain")
				case "redirect":
					http.Redirect(w, r, "/other", http.StatusFound)
					return
				}
				w.Write([]byte(tc.body))
			})
			c.paired = strings.HasPrefix(tc.name, "paired-")
			if tc.name == "tunnel" {
				c.tunnel = &remote.Session{}
			}
			if got := c.SessionPTYUnsupported(t.Context()); got != tc.want {
				t.Fatalf("ptyUnsupported = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHostTerminalNeedsOwnerAndExplicitSupport(t *testing.T) {
	for _, kind := range []string{"paired", "tunnel", "missing", "guest", "no-pty", "malformed"} {
		t.Run(kind, func(t *testing.T) {
			c := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/dsh-go/v1/capabilities":
					if kind == "paired" || kind == "tunnel" {
						t.Error("forwarded client reached Host terminal API")
					}
					features := []string{"host-terminal"}
					if kind == "missing" {
						features = nil
					}
					json.NewEncoder(w).Encode(object{"v": 1, "capabilities": features})
				case "/api/hostTerminal/capabilities":
					if kind == "missing" {
						t.Error("undeclared Host terminal was probed")
					}
					id, args := readCall(t, r)
					if len(args) != 0 {
						t.Error("unexpected probe arguments")
					}
					result := object{"ok": true, "value": object{"hostTerminal": false}}
					if kind == "malformed" {
						result["value"] = object{"hostTerminal": "yes"}
					}
					if kind == "guest" {
						result = object{"ok": false, "error": object{"code": "owner-required"}}
					}
					json.NewEncoder(w).Encode(object{"type": "server-response", "rpcId": id, "result": result})
				default:
					t.Error("unsupported Host reached stream or mutation")
				}
			})
			switch kind {
			case "paired":
				c.paired = true
			case "tunnel":
				c.tunnel = &remote.Session{}
			}
			if c.HostTerminalAvailable(t.Context()) {
				t.Fatal("unexpected Host terminal capability")
			}
			for _, input := range []chan any{nil, make(chan any)} {
				if err := c.WatchHostTerminal(t.Context(), "one", input, nil); !errors.Is(err, errHostTerminal) {
					t.Fatal("unauthorized stream")
				}
			}
		})
	}
}
