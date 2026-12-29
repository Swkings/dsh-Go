package dsh

import (
	"context"
	"errors"
	"reflect"
)

type RuntimeField struct {
	Namespace string   `json:"namespace"`
	Key       string   `json:"key"`
	Value     any      `json:"value"`
	Revision  int64    `json:"revision"`
	Custom    bool     `json:"custom"`
	Writable  bool     `json:"writable"`
	Min       *float64 `json:"min,omitempty"`
	Max       *float64 `json:"max,omitempty"`
	Step      *float64 `json:"step,omitempty"`
}

type RuntimeEdit struct {
	Namespace string `json:"namespace"`
	Key       string `json:"key"`
	Revision  int64  `json:"revision"`
	Reset     bool   `json:"reset"`
	Value     any    `json:"value"`
}

var (
	errSettingConflict   = errors.New("settings/conflict")
	errSettingRejected   = errors.New("settings/rejected")
	errSettingUnknown    = errors.New("settings/unknown")
	errSettingUnverified = errors.New("settings/unverified")
)

// A home/CLI override above the profile locks the entire namespace. Both
// subagent namespaces contain only scalar fields or whole-array replacements.
func subagentWritable(view object, keys ...string) bool {
	if view["writable"] == false {
		return false
	}
	for _, key := range keys {
		value, hasValue := obj(view["value"])[key]
		if user, ok := obj(view["user"])[key]; ok {
			if hasValue && !reflect.DeepEqual(user, value) {
				return false
			}
		} else if base, ok := obj(view["base"])[key]; ok && !reflect.DeepEqual(base, value) {
			return false
		}
	}
	return true
}

func inheritedSetting(view object, key string) any {
	if base := obj(view["base"])[key]; base != nil {
		return base
	}
	_, node, _ := settingSchema(view, key)
	return obj(node["meta"])["default"]
}

func (c *Client) RuntimeFields(ctx context.Context) ([]RuntimeField, error) {
	views, writable, err := c.settingViews(ctx)
	if err != nil {
		return nil, err
	}
	return runtimeFields(views, writable), nil
}

// Keep the rest of settings/describe (including unrelated plugin settings)
// out of the WebView. Both shells may be present on a Windows host.
func runtimeFields(views map[string]object, writable bool) []RuntimeField {
	fields := []RuntimeField{}
	number := func(v any) *float64 {
		if n, ok := v.(float64); ok {
			return &n
		}
		return nil
	}
	add := func(ns, key, kind string) {
		view := views[ns]
		refs, node, rev := settingSchema(view, key)
		value := obj(view["value"])[key]
		if node["type"] != kind || !refs.accepts(node, value) {
			return
		}
		_, custom := obj(view["user"])[key]
		meta := obj(node["meta"])
		canWrite := writable && view["writable"] != false
		if ns == "subagent" {
			if rev > 1<<53-1 {
				return
			}
			canWrite = canWrite && subagentWritable(view, "maxDepth", "maxActiveSubagents")
		}
		fields = append(fields, RuntimeField{
			Namespace: ns, Key: key, Value: value, Revision: rev, Custom: custom,
			Writable: canWrite,
			Min:      number(meta["min"]), Max: number(meta["max"]), Step: number(meta["step"]),
		})
	}
	add("agent-loop", "maxParallelToolCalls", "number")
	add("system-prompt", "personaPrefix", "string")
	add("system-prompt", "personaSuffix", "string")
	add("action-cards", "enabled", "boolean")
	add("subagent", "maxDepth", "number")
	add("subagent", "maxActiveSubagents", "number")
	shell := "bash-sandbox"
	if views[shell] == nil {
		shell = "pwsh-sandbox"
	}
	for _, key := range []string{"timeoutMs", "maxOutputBytes", "maxTimeoutMs", "maxSpillBytes", "graceMs"} {
		add(shell, key, "number")
	}
	return fields
}

func (e RuntimeEdit) find(fields []RuntimeField) *RuntimeField {
	for i, f := range fields {
		if f.Namespace == e.Namespace && f.Key == e.Key {
			return &fields[i]
		}
	}
	return nil
}

func (c *Client) EditRuntime(ctx context.Context, edit RuntimeEdit) ([]RuntimeField, error) {
	views, writable, err := c.settingViews(ctx)
	if err != nil {
		return nil, err
	}
	current := edit.find(runtimeFields(views, writable))
	if current == nil {
		return nil, errSettingRejected
	}
	if !current.Writable {
		return nil, errProfileReadOnly
	}
	if current.Revision != edit.Revision {
		return nil, errSettingConflict
	}
	view := views[edit.Namespace]
	op := object{"op": "unset", "path": []string{edit.Key}}
	if !edit.Reset {
		refs, node, _ := settingSchema(view, edit.Key)
		if !refs.accepts(node, edit.Value) {
			return nil, errSettingRejected
		}
		if edit.Namespace == "subagent" && edit.Value == inheritedSetting(view, edit.Key) {
			edit.Reset = true
		} else {
			op["op"], op["value"] = "set", edit.Value
		}
	}
	receipt, err := c.mutateRuntime(ctx, edit.Namespace, edit.Revision, []object{op})
	if err != nil {
		return nil, err
	}
	fields, err := c.RuntimeFields(ctx)
	next := edit.find(fields)
	if err != nil || next == nil || (edit.Reset && next.Custom) || (!edit.Reset && next.Value != edit.Value) {
		return nil, errSettingUnverified
	}
	if edit.Namespace == "subagent" {
		if !verifiedRevision(receipt, edit.Namespace, edit.Revision, next.Revision) ||
			edit.Reset && next.Value != inheritedSetting(view, edit.Key) {
			return nil, errSettingUnverified
		}
	}
	return fields, nil
}

func (c *Client) mutateRuntime(ctx context.Context, ns string, revision int64, ops []object) (object, error) {
	receipt, err := c.Call(ctx, "settings/mutate", object{"ns": ns, "expectedRevision": revision, "ops": ops})
	if err != nil {
		if problem, ok := errors.AsType[*RemoteError](err); ok {
			switch problem.Code {
			case "settings/conflict":
				return nil, errSettingConflict
			case "settings/rejected", "gateway/bad-request":
				return nil, errSettingRejected
			case "remote-access/denied", "gateway/forbidden":
				return nil, errProfileReadOnly
			}
		}
		return nil, errSettingUnknown
	}
	return obj(receipt), nil
}

func verifiedRevision(receipt object, namespace string, before, after int64) bool {
	rev, ok := integer(receipt["revision"])
	return ok && receipt["ns"] == namespace && rev > before && rev == after
}
