package dsh

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestProviderDraftDiscovery(t *testing.T) {
	input := uuid()
	for _, tc := range []struct{ api, suffix, base string }{
		{"openai-completions", "/v1/chat/completions", "/v1"},
		{"openai-responses", "/v1/responses/", "/v1"},
		{"anthropic-messages", "/v1/messages", ""},
	} {
		t.Run(tc.api, func(t *testing.T) {
			const prefix = "https://api.example/gateway"
			c := profileClient(t, func(method string, args object) object {
				want := object{"settingsNs": providerNS, "request": object{"baseURL": prefix + tc.base, "api": tc.api, "apiKey": input}}
				if method != "llm/discoverModels" || !reflect.DeepEqual(args, want) {
					t.Fatal("discovery must send only normalized draft inputs")
				}
				return object{"ok": true, "value": []any{
					object{"id": "small", "name": "Small", "contextWindow": 8192, "maxTokens": 2048, "inputModalities": []string{"text", "image", "unknown"}, "headers": object{"extra": "private"}},
					object{"id": "small"}, object{"id": input}, object{"id": "large", "name": "echo " + input}, object{"id": "CUSTOM_TEST_API_KEY"},
				}}
			})
			d, err := c.DiscoverProvider(t.Context(), tc.api, prefix+tc.suffix, input)
			want := []ProviderModel{{ID: "small", Name: "Small", ContextWindow: 8192, MaxTokens: 2048, Input: []string{"text", "image"}}}
			if err != nil || d.BaseURL != prefix+tc.base || !reflect.DeepEqual(d.Models, want) {
				t.Fatal("unsafe discovery projection", err)
			}
			data, _ := json.Marshal(d)
			if strings.Contains(string(data), input) || strings.Contains(string(data), "private") {
				t.Fatal("draft credential echoed")
			}
		})
	}
}

func TestProviderDiscoveryFallback(t *testing.T) {
	const origin = "https://models.example"
	for _, tc := range []struct {
		api, address, code string
		retry              bool
	}{
		{"openai-completions", origin, "llm/model-discovery-rejected", true},
		{"openai-responses", origin + "/", "llm/model-discovery-rejected", true},
		{"openai-completions", origin + "/path", "llm/model-discovery-rejected", false},
		{"anthropic-messages", origin, "llm/model-discovery-rejected", false},
		{"openai-completions", origin, "access/refused", false},
	} {
		calls := 0
		c := profileClient(t, func(method string, args object) object {
			calls++
			request := obj(args["request"])
			if method != "llm/discoverModels" || len(request) != 2 || request["api"] != tc.api || calls > 2 {
				t.Fatal("unexpected probe")
			}
			if calls == 1 {
				return object{"ok": false, "error": object{"code": tc.code, "message": "private-url answered 404"}}
			}
			if request["baseURL"] != origin+"/v1" {
				t.Fatal("fallback changed origin")
			}
			return object{"ok": true, "value": []any{}}
		})
		got, err := c.DiscoverProvider(t.Context(), tc.api, tc.address, "")
		if tc.retry {
			if err != nil || calls != 2 || got.BaseURL != origin+"/v1" {
				t.Fatal("missing /v1 fallback", err)
			}
		} else if err != errProviderDiscovery || calls != 1 {
			t.Fatal("unexpected fallback", err)
		}
	}
}

func TestProviderDiscoveryFailures(t *testing.T) {
	input := uuid()
	const method = "llm/discoverModels"
	for _, tc := range []struct {
		name     string
		response object
		want     error
	}{
		{"old Host", object{"ok": false, "error": object{"code": "gateway/invocation-unavailable", "details": object{"endpoint": method}}}, errProviderUnavailable},
		{"denied", object{"ok": false, "error": object{"code": "llm/model-discovery-rejected", "message": input + " answered 401"}}, errProviderDiscovery},
		{"unexpected shape", object{"ok": true, "value": object{"message": input}}, errProviderDiscovery},
		{"credential echo", object{"ok": true, "value": []object{{"id": "model", "name": input}}}, errProviderDiscovery},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := profileClient(t, func(m string, args object) object {
				calls++
				if m != method {
					t.Fatal("unexpected discovery method")
				}
				return tc.response
			})
			got, err := c.DiscoverProvider(t.Context(), "openai-completions", "https://api.example", input)
			if got != nil || err != tc.want || calls != 1 {
				t.Fatal("unsafe or repeated discovery")
			}
		})
	}
}

func TestProviderDraftValidation(t *testing.T) {
	c := profileClient(t, func(string, object) object { t.Fatal("invalid draft reached the Host"); return nil })
	for _, addr := range []string{"", "file:///tmp/text", "https://not a host", "https://user@host", "https://host/?query", "https://host/#part", "https://host/%0D", "https://host/private-input"} {
		if _, err := c.DiscoverProvider(t.Context(), "openai-completions", addr, "private-input"); err != errProviderInvalid {
			t.Fatal("unsafe endpoint", err)
		}
	}
	for _, key := range []string{"", "  ", "NAME=assignment", "'quoted'", "非 ASCII"} {
		if _, err := c.SetProviderKey(t.Context(), 1, "custom-test", key); err != errProviderKey {
			t.Fatal("invalid key", err)
		}
	}
	for _, change := range []func(*ProviderDraft){
		func(d *ProviderDraft) { d.API = "unsupported" },
		func(d *ProviderDraft) { d.Models = nil },
		func(d *ProviderDraft) { d.Models[0].ID = "two words" },
		func(d *ProviderDraft) { d.Models[0].ID = d.Models[1].ID },
		func(d *ProviderDraft) { d.Models[0].Input = []string{"audio"} },
		func(d *ProviderDraft) { d.Models[0].MaxTokens = -1 },
		func(d *ProviderDraft) { d.Name = "Bearer private-input" },
	} {
		v := exampleProvider()
		change(&v)
		if _, err := c.CreateProvider(t.Context(), 1, v); err != errProviderInvalid {
			t.Fatal("invalid draft", err)
		}
	}
}
