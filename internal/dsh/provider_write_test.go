package dsh

import "testing"

func TestProviderWriteReceipts(t *testing.T) {
	for _, tc := range []struct {
		name, method, code string
		want               error
	}{
		{"settings lost", "settings/mutate", "", errProviderUnverified},
		{"credentials lost", "credentials/set", "", errProviderUnverified},
		{"clear lost", "credentials/unset", "", errProviderUnverified},
		{"CAS refused", "settings/mutate", "settings/conflict", errProviderConflict},
		{"profile refused", "settings/mutate", "settings/rejected", errProviderRejected},
		{"credential refused", "credentials/set", "credential/rejected", errProviderRejected},
		{"clear refused", "credentials/unset", "credential/rejected", errProviderRejected},
		{"unknown", "credentials/set", "private-code", errProviderUnverified},
		{"old Host", "settings/mutate", "gateway/invocation-unavailable", errProviderUnavailable},
		{"missing status", "credentials/describe", "gateway/invocation-unavailable", errProviderUnavailable},
		{"unconfirmed write", "credentials/set", "unchanged", errProviderUnverified},
		{"unconfirmed clear", "credentials/unset", "unchanged", errProviderUnverified},
		{"unconfirmed read", "settings/mutate", "unchanged", errProviderUnverified},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newProviderHost(t)
			const id = "custom-first"
			h.add(id, testRoute(id))
			if tc.method == "credentials/unset" {
				h.keys[providerRef(id)] = providerCredential{true, true}
			}
			attempts := 0
			c := profileClient(t, func(method string, args object) object {
				if method != tc.method {
					return h.call(method, args)
				}
				attempts++
				switch tc.code {
				case "":
					return nil
				case "unchanged":
					return object{"ok": true, "value": object{"ns": providerNS, "revision": 4}}
				default:
					return object{"ok": false, "error": object{"code": tc.code, "message": "private-error", "details": object{"endpoint": method}}}
				}
			})
			var err error
			switch tc.method {
			case "settings/mutate":
				_, err = c.CreateProvider(t.Context(), 3, exampleProvider())
			case "credentials/unset":
				_, err = c.RemoveProviderKey(t.Context(), 3, id)
			default:
				_, err = c.SetProviderKey(t.Context(), 3, id, uuid())
			}
			if err != tc.want || attempts != 1 || len(h.writes) != 0 {
				t.Fatal("retried or misclassified uncertain write", err)
			}
		})
	}
}

func TestProviderCredentialReadback(t *testing.T) {
	for _, change := range []string{"destination", "revision", "shared", "missing status"} {
		t.Run(change, func(t *testing.T) {
			const id = "custom-first"
			h := newProviderHost(t)
			h.add(id, testRoute(id))
			c := profileClient(t, func(method string, args object) object {
				if change == "missing status" && method == "credentials/describe" && len(h.writes) > 0 {
					return object{"ok": true, "value": object{providerRef(id): object{"writable": true}}}
				}
				result := h.call(method, args)
				if method == "credentials/set" {
					switch change {
					case "destination":
						obj(h.routes("value")[id])["baseURL"] = "https://elsewhere.example"
					case "revision":
						h.view["revision"] = 4
					case "shared":
						h.add("other", object{"apiKeyEnv": providerRef(id)})
					}
				}
				return result
			})
			if _, err := c.SetProviderKey(t.Context(), 3, id, uuid()); err != errProviderUnverified || len(h.writes) != 1 {
				t.Fatal("claimed unverified credential update", err)
			}
		})
	}
}

func TestProviderMissingAuthority(t *testing.T) {
	for _, missing := range []string{"revision", "user", "base", "value", "settingsPath", "settingsNs", "malformed base"} {
		h := newProviderHost(t)
		switch missing {
		case "settingsPath", "settingsNs":
			h.add("legacy", testRoute("legacy"))
			delete(h.directory["legacy"], missing)
		case "malformed base":
			obj(h.view["base"])["providers"] = []string{"legacy"}
		default:
			delete(h.view, missing)
		}
		c := profileClient(t, h.call)
		if _, err := c.CreateProvider(t.Context(), 3, exampleProvider()); err != errProviderUnavailable || len(h.writes) != 0 {
			t.Fatal("unsafe legacy write", err)
		}
	}
}
