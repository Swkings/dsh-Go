package dsh

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"reflect"
	"testing"

	"github.com/Swkings/dsh-Go/internal/share"
)

type profileRPC func(method string, args object) object

func (rpc profileRPC) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	var msg object
	if err := json.NewDecoder(req.Body).Decode(&msg); err != nil {
		return nil, err
	}
	result := rpc(str(msg["method"]), obj(obj(msg["payload"])["args"]))
	if result == nil {
		return nil, io.ErrUnexpectedEOF
	}
	body, err := json.Marshal(object{"type": "server-response", "rpcId": msg["rpcId"], "result": result})
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body))}, nil
}

func profileClient(t *testing.T, rpc profileRPC) *Client {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	return &Client{base: "http://127.0.0.1", cookie: &http.Cookie{Name: "fixture"}, http: &http.Client{Transport: rpc}, life: ctx, cancel: cancel}
}

// ui-theme.fontSize and ui-workspace.recentViewLimit, both 16.
func twoFieldProfile(t *testing.T) *share.Profile {
	t.Helper()
	p, err := share.DecodeProfile([]byte("HcoxDoAgEAXRu_waCxsLzmBnYm900Q0KBlZJJNxdpZvkTcYN3SpYdgs0zuAN7wSFSCLs1gidcXEjGx30t_FOBn6-bruifko-2HhOc-VAMzkZmVLPB0u9SnkB.Wa8k1v1s"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProfileDartFixture(t *testing.T) {
	data, err := os.ReadFile("../../packages/dsh_client/test/fixtures/settings_describe.json")
	if err != nil {
		t.Fatal(err)
	}
	var desc object
	if json.Unmarshal(data, &desc) != nil {
		t.Fatal("invalid settings fixture")
	}
	c := profileClient(t, func(method string, args object) object {
		if method != "settings/describe" {
			t.Fatalf("unexpected method %s", method)
		}
		return object{"ok": true, "value": desc}
	})
	ctx := t.Context()
	p := twoFieldProfile(t)
	plan, err := c.PreviewProfile(ctx, p)
	if err != nil || len(plan.Changes) != 1 || plan.Changes[0].Namespace != "ui-theme" || plan.Changes[0].Current != float64(14) || plan.Skipped != 1 {
		t.Fatalf("older host schema not honored: %v", err)
	}
	desc["writable"] = false
	if _, err := c.PreviewProfile(ctx, p); err != errProfileReadOnly {
		t.Fatalf("read-only profile: %v", err)
	}
	if _, err := c.ApplyProfile(ctx, plan, []string{plan.Changes[0].ID}); err != errProfileReadOnly {
		t.Fatalf("lost write permission: %v", err)
	}
	delete(desc, "namespaces")
	if _, err := c.PreviewProfile(ctx, p); err != errProfileUnavailable {
		t.Fatalf("malformed description: %v", err)
	}
}

func profileView(namespace, field string) object {
	node := object{"type": "number", "meta": object{"min": float64(10), "max": float64(20), "step": float64(2)}}
	return object{
		"ns": namespace, "revision": float64(3), "value": object{field: float64(14)},
		"schema": object{"type": "object", "dict": object{field: node}},
	}
}

func TestProfileFieldChecks(t *testing.T) {
	item := twoFieldProfile(t).Settings()[0]
	for _, tc := range []struct {
		name  string
		alter func(view, node object)
	}{
		{"disabled", func(_, node object) { obj(node["meta"])["disabled"] = true }},
		{"hidden", func(view, _ object) { obj(view["schema"])["meta"] = object{"hidden": true} }},
		{"volatile", func(_, node object) { obj(node["meta"])["volatile"] = true }},
		{"secret", func(_, node object) { obj(node["meta"])["role"] = "secret" }},
		{"reference", func(_, node object) { obj(node["meta"])["role"] = "credential-ref" }},
		{"slot", func(view, _ object) { view["secrets"] = []any{object{"path": []any{"fontSize"}}} }},
		{"read-only", func(view, _ object) { view["writable"] = false }},
		{"invalid-revision", func(view, _ object) { view["revision"] = "unknown" }},
		{"missing-schema", func(view, _ object) { delete(view, "schema") }},
		{"unbounded-current-text", func(view, _ object) { view["value"] = object{"fontSize": "private-field"} }},
		{"sensitive-user-layer", func(view, _ object) { view["user"] = object{"fontSize": object{"key": "private-field"}} }},
		{"wrong-type", func(_, node object) { node["type"] = "string" }},
		{"out-of-range", func(_, node object) { obj(node["meta"])["max"] = float64(15) }},
		{"step", func(_, node object) { obj(node["meta"])["step"] = float64(5) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := profileView("ui-theme", "fontSize")
			node := obj(obj(obj(view["schema"])["dict"])["fontSize"])
			tc.alter(view, node)
			if current, _, ok := profileField(view, item); ok || current != nil {
				t.Fatal("field should be omitted")
			}
		})
	}
	item = share.ProfileSetting{Namespace: "ui-theme", Field: "preference", Value: "dark"}
	choice := object{"type": "const", "value": "light"}
	view := object{"revision": float64(1), "value": object{"preference": "light"}, "schema": object{"uid": float64(1), "refs": object{
		"1": object{"type": "object", "dict": object{"preference": float64(2)}},
		"2": object{"type": "union", "list": []any{float64(3)}}, "3": choice,
	}}}
	if _, _, ok := profileField(view, item); ok {
		t.Fatal("unsupported enum option")
	}
	choice["value"] = "dark"
	if current, _, ok := profileField(view, item); !ok || current != "light" {
		t.Fatal("valid enum rejected")
	}
	obj(view["value"])["preference"] = "private-field"
	if current, _, ok := profileField(view, item); ok || current != nil {
		t.Fatal("arbitrary prior text exposed")
	}
}

func TestProfileReviewBinding(t *testing.T) {
	ctx := t.Context()
	view := profileView("ui-theme", "fontSize")
	writes := 0
	c := profileClient(t, func(method string, args object) object {
		switch method {
		case "settings/describe":
			return object{"ok": true, "value": object{"writable": true, "namespaces": []any{view, profileView("ui-workspace", "recentViewLimit")}}}
		case "settings/mutate":
			writes++
			want := object{"ns": "ui-theme", "expectedRevision": float64(3), "ops": []any{object{"op": "set", "path": []any{"fontSize"}, "value": float64(16)}}}
			if !reflect.DeepEqual(args, want) {
				t.Fatal("mutation was not bound to reviewed paths and values")
			}
			view["value"] = object{"fontSize": float64(16)}
			view["base"] = object{"fontSize": float64(16)}
			return object{"ok": true, "value": view}
		default:
			t.Fatalf("unexpected method %s", method)
			return nil
		}
	})
	plan, err := c.PreviewProfile(ctx, twoFieldProfile(t))
	if err != nil || len(plan.Changes) != 2 {
		t.Fatalf("preview: %v", err)
	}
	id := plan.Changes[0].ID
	other := profileClient(t, nil)
	if _, err := other.ApplyProfile(ctx, plan, []string{id}); err != errProfileStale {
		t.Fatalf("cross-connection replay: %v", err)
	}
	for _, ids := range [][]string{nil, {"unknown"}, {id, id}} {
		if _, err := c.ApplyProfile(ctx, plan, ids); err != errProfileSelection {
			t.Fatalf("unreviewed selection: %v", err)
		}
	}
	plan.Changes[0].Path[0] = "private-field"
	plan.Changes[0].Value = "unreviewed"
	plan.Changes[0].Namespace = "account"
	result, err := c.ApplyProfile(ctx, plan, []string{id})
	if err != nil || len(result) != 1 || result[0].Status != "applied" || writes != 1 {
		t.Fatalf("readback: %v %v", result, err)
	}
	if _, err := c.ApplyProfile(ctx, plan, []string{id}); err != errProfileStale || writes != 1 {
		t.Fatalf("duplicate replay: %v", err)
	}
}

func TestProfileOutcomes(t *testing.T) {
	for _, tc := range []struct {
		scenario, first, second string
		writes                  int
	}{
		{"lost", "unknown", "skipped", 1},
		{"internal-error", "unknown", "skipped", 1},
		{"settings/conflict", "conflict", "applied", 2},
		{"settings/rejected", "rejected", "applied", 2},
		{"missing-user-layer", "unverified", "applied", 2},
		{"failed-readback", "unverified", "unverified", 2},
		{"changed-revision", "conflict", "applied", 1},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			ctx := t.Context()
			theme, workspace := profileView("ui-theme", "fontSize"), profileView("ui-workspace", "recentViewLimit")
			writes := 0
			c := profileClient(t, func(method string, args object) object {
				switch method {
				case "settings/describe":
					if writes != 0 && tc.scenario == "failed-readback" {
						return nil
					}
					return object{"ok": true, "value": object{"writable": true, "namespaces": []any{theme, workspace}}}
				case "settings/mutate":
					writes++
					if args["ns"] == "ui-theme" {
						switch tc.scenario {
						case "lost":
							return nil
						case "internal-error", "settings/conflict", "settings/rejected":
							return object{"ok": false, "error": object{"code": tc.scenario, "message": "private-field"}}
						}
						theme["value"] = object{"fontSize": float64(16)}
					} else {
						workspace["value"] = object{"recentViewLimit": float64(16)}
						workspace["user"] = workspace["value"]
					}
					return object{"ok": true}
				default:
					t.Fatalf("unexpected method %s", method)
					return nil
				}
			})
			plan, err := c.PreviewProfile(ctx, twoFieldProfile(t))
			if err != nil || len(plan.Changes) != 2 {
				t.Fatal("missing preview")
			}
			if tc.scenario == "changed-revision" {
				theme["revision"] = float64(4)
			}
			result, err := c.ApplyProfile(ctx, plan, []string{plan.Changes[0].ID, plan.Changes[1].ID})
			if err != nil || len(result) != 2 || result[0].Status != tc.first || result[1].Status != tc.second || writes != tc.writes {
				t.Fatalf("statuses: %v %v, writes %d", result, err, writes)
			}
		})
	}
}
