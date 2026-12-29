package dsh

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/Swkings/dsh-Go/internal/remote"
)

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
