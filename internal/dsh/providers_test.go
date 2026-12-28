package dsh

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type providerHost struct {
	t          *testing.T
	view       object
	writable   bool
	namespaces []any
	directory  map[string]object
	keys       map[string]providerCredential
	described  []string
	writes     []string
}

func newProviderHost(t *testing.T) *providerHost {
	view := object{
		"ns": providerNS, "revision": 3, "base": object{"providers": object{}},
		"user": object{"providers": object{}}, "value": object{"providers": object{}},
	}
	return &providerHost{t: t, view: view, writable: true, namespaces: []any{view}, directory: map[string]object{}, keys: map[string]providerCredential{}}
}

func (h *providerHost) routes(layer string) object {
	return obj(obj(h.view[layer])["providers"])
}

func (h *providerHost) add(id string, route object) {
	h.routes("value")[id] = route
	h.routes("user")[id] = route
	h.directory[id] = object{"provider": id, "declared": true, "settingsNs": providerNS, "settingsPath": []string{"providers", id}}
}

func testRoute(id string) object {
	return object{"api": "openai-completions", "baseURL": "https://models.example/v1", "apiKeyEnv": providerRef(id),
		"models": []object{{"id": "small", "name": "Small", "contextWindow": 8192, "input": []string{"text", "image"}}}}
}

func (h *providerHost) call(method string, args object) object {
	h.t.Helper()
	ok := func(v any) object { return object{"ok": true, "value": v} }
	switch method {
	case "settings/describe":
		return ok(object{"writable": h.writable, "namespaces": h.namespaces})
	case "llm/listConfigurableProviders":
		items := []object{}
		for _, v := range h.directory {
			items = append(items, v)
		}
		return ok(items)
	case "credentials/describe":
		rows := object{}
		refs := list(args["refs"])
		if len(refs) > 64 {
			h.t.Fatal("credential batch above Host limit")
		}
		for _, raw := range refs {
			ref := str(raw)
			h.described = append(h.described, ref)
			status, exists := h.keys[ref]
			rows[ref] = object{"configured": status.configured, "writable": !exists || status.writable, "masked": "private-mask"}
		}
		return ok(rows)
	case "settings/mutate":
		h.writes = append(h.writes, method)
		ops := list(args["ops"])
		if args["ns"] != providerNS || len(ops) != 1 || args["expectedRevision"] != float64(h.view["revision"].(int)) {
			h.t.Fatal("mutation was not tied to the preview")
		}
		op := obj(ops[0])
		path := list(op["path"])
		if len(path) != 2 || path[0] != "providers" {
			h.t.Fatal("unexpected provider target")
		}
		id := str(path[1])
		switch op["op"] {
		case "set":
			value := obj(op["value"])
			if len(value) != 5 || value["apiKeyEnv"] != providerRef(id) || h.directory[id] != nil {
				h.t.Fatal("unsafe profile write")
			}
			h.add(id, value)
		case "unset":
			delete(h.directory, id)
			delete(h.routes("value"), id)
			delete(h.routes("user"), id)
		default:
			h.t.Fatal("unexpected settings action")
		}
		h.view["revision"] = h.view["revision"].(int) + 1
		return ok(h.view)
	case "credentials/set", "credentials/unset":
		h.writes = append(h.writes, method)
		configured := method == "credentials/set"
		if configured != (str(args["value"]) != "") {
			h.t.Fatal("wrong credential operation")
		}
		h.keys[str(args["ref"])] = providerCredential{configured, true}
		return ok(nil)
	default:
		h.t.Fatal("unexpected provider RPC")
		return nil
	}
}

func exampleProvider() ProviderDraft {
	return ProviderDraft{Name: "Bay Light", API: "openai-completions", BaseURL: "https://models.example/v1/chat/completions/",
		Models: []ProviderModel{{ID: "small", Name: "Small", ContextWindow: 8192, MaxTokens: 512, Input: []string{"text", "image"}}, {ID: "code"}}}
}

func TestProviderLifecycle(t *testing.T) {
	ctx := t.Context()
	h := newProviderHost(t)
	c := profileClient(t, h.call)
	first, err := c.Providers(ctx)
	if err != nil || len(first.Providers) != 0 || !first.Writable {
		t.Fatal("empty catalog", err)
	}
	draft := exampleProvider()
	added, err := c.CreateProvider(ctx, first.Revision, draft)
	if err != nil || added.CreatedID != "custom-bay-light" || added.Revision != 4 || len(added.Providers) != 1 {
		t.Fatal("create readback", err)
	}
	row := added.Providers[0]
	if row.ID != added.CreatedID || row.BaseURL != "https://models.example/v1" || row.Name != draft.Name || row.Configured || !row.KeyWritable || !row.Removable || !reflect.DeepEqual(row.Models, draft.Models) {
		t.Fatal("incomplete provider projection")
	}
	if _, err := c.SetProviderKey(ctx, 3, row.ID, "test-input"); err != errProviderConflict {
		t.Fatal("stale key change", err)
	}
	configured, err := c.SetProviderKey(ctx, 4, row.ID, "test-input")
	if err != nil || !configured.Providers[0].Configured || configured.CreatedID != "" {
		t.Fatal("key status", err)
	}
	cleared, err := c.RemoveProviderKey(ctx, 4, row.ID)
	if err != nil || cleared.Providers[0].Configured {
		t.Fatal("key was not cleared", err)
	}
	if _, err := c.SetProviderKey(ctx, 4, row.ID, "replacement"); err != nil {
		t.Fatal(err)
	}
	removed, err := c.RemoveProvider(ctx, 4, row.ID)
	if err != nil || len(removed.Providers) != 0 || !h.keys[providerRef(row.ID)].configured {
		t.Fatal("route removal must keep credential", err)
	}
	if _, err := c.RemoveProviderKey(ctx, removed.Revision, row.ID); err != errProviderConflict {
		t.Fatal("orphan key was writable", err)
	}
	draft.BaseURL = "https://other.example"
	fresh, err := c.CreateProvider(ctx, removed.Revision, draft)
	if err != nil || fresh.CreatedID == row.ID || fresh.Providers[0].Configured {
		t.Fatal("route reused retained key", err)
	}
	if !slices.Equal(h.writes, []string{"settings/mutate", "credentials/set", "credentials/unset", "credentials/set", "settings/mutate", "settings/mutate"}) {
		t.Fatal("unexpected side effects")
	}
}

func TestProviderOwnership(t *testing.T) {
	ctx := t.Context()
	const id = "custom-bay-light"
	for name, protect := range map[string]func(*providerHost){
		"catalog only": func(h *providerHost) {
			delete(h.routes("user"), id)
			delete(h.routes("value"), id)
			h.directory[id]["declared"] = false
		},
		"catalog":     func(h *providerHost) { h.directory[id]["declared"] = false },
		"row":         func(h *providerHost) { h.directory[id]["settingsPath"] = []string{} },
		"namespace":   func(h *providerHost) { h.directory[id]["settingsNs"] = "external" },
		"inherited":   func(h *providerHost) { h.routes("base")[id] = object{} },
		"base only":   func(h *providerHost) { delete(h.routes("user"), id) },
		"private":     func(h *providerHost) { h.view["secrets"] = []object{{"path": []string{"providers", id, "baseURL"}}} },
		"foreign ref": func(h *providerHost) { obj(h.routes("value")[id])["apiKeyEnv"] = "FOREIGN_REF" },
		"shared ref":  func(h *providerHost) { h.add("other", object{"apiKeyEnv": providerRef(id)}) },
		"alias":       func(h *providerHost) { h.add("custom-bay_light", object{"apiKeyEnv": providerRef(id)}) },
		"other row": func(h *providerHost) {
			h.namespaces = append(h.namespaces, object{"ns": "another", "value": object{"apiKeyEnv": providerRef(id)}})
		},
		"url credentials": func(h *providerHost) { obj(h.routes("value")[id])["baseURL"] = "https://user:private@models.example" },
	} {
		t.Run(name, func(t *testing.T) {
			h := newProviderHost(t)
			h.add(id, testRoute(id))
			protect(h)
			c := profileClient(t, h.call)
			got, err := c.Providers(ctx)
			if err != nil || len(got.Providers) != 0 {
				t.Fatal("unexpectedly claimed provider", err)
			}
			if _, err := c.SetProviderKey(ctx, 3, id, "test-input"); err != errProviderConflict {
				t.Fatal("unsafe key set", err)
			}
			if _, err := c.RemoveProviderKey(ctx, 3, id); err != errProviderConflict {
				t.Fatal("unsafe key removal", err)
			}
			if _, err := c.RemoveProvider(ctx, 3, id); err != errProviderConflict {
				t.Fatal("unsafe deletion", err)
			}
			if len(h.writes)+len(h.described) != 0 {
				t.Fatal("accessed another route's credential")
			}
			fresh, err := c.CreateProvider(ctx, 3, exampleProvider())
			if err != nil || fresh.CreatedID != id+"-2" {
				t.Fatal("overwrote existing route", err)
			}
		})
	}
}

func TestProviderReadOnlyAndPrivacy(t *testing.T) {
	h := newProviderHost(t)
	for i := range 65 {
		id := fmt.Sprintf("custom-route-%d", i)
		v := testRoute(id)
		v["headers"] = object{"x-private": "private-value"}
		h.add(id, v)
		h.directory[id]["error"] = "private-diagnostic"
	}
	const id = "custom-route-0"
	h.keys[providerRef(id)] = providerCredential{true, false}
	c := profileClient(t, h.call)
	got, err := c.Providers(t.Context())
	if err != nil || len(got.Providers) != 65 || !got.find(id).Configured || got.find(id).KeyWritable {
		t.Fatal("wrong credential status", err)
	}
	info, _ := json.Marshal(got)
	if strings.Contains(string(info), "private") || strings.Contains(string(info), "_API_KEY") || strings.Contains(string(info), "headers") {
		t.Fatal("private details escaped projection")
	}
	if _, err := c.RemoveProviderKey(t.Context(), 3, id); err != errProviderReadOnly {
		t.Fatal("environment key was writable", err)
	}
	h.writable = false
	if _, err := c.CreateProvider(t.Context(), 3, exampleProvider()); err != errProviderReadOnly {
		t.Fatal(err)
	}
	if _, err := c.RemoveProvider(t.Context(), 3, id); err != errProviderReadOnly || len(h.writes) != 0 {
		t.Fatal("ignored Host write guard", err)
	}
}
