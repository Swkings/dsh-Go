package dsh

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

type PermissionPreset struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type PermissionDefaults struct {
	Options        []PermissionPreset `json:"options"`
	DefaultOptions []PermissionPreset `json:"defaultOptions"`
	DefaultPreset  string             `json:"defaultPreset"`
	Revision       int64              `json:"revision"`
	Writable       bool               `json:"writable"`
	InvalidDefault bool               `json:"invalidDefault"`
}

func permissionOptions(raw any) []PermissionPreset {
	options := []PermissionPreset{}
	for _, item := range list(raw) {
		o := obj(item)
		value := str(o["value"])
		if value == "" || value == "custom" || value != strings.TrimSpace(value) || privacy.UnsafeLabel(value) {
			continue
		}
		name, description := str(o["name"]), str(o["description"])
		if privacy.UnsafeLabel(name) {
			name = ""
		}
		if privacy.Sensitive(description) {
			description = ""
		}
		options = append(options, PermissionPreset{value, name, description})
	}
	return options
}

func (c *Client) PermissionDefaults(ctx context.Context) (*PermissionDefaults, error) {
	s, _, err := c.permissionDefaults(ctx)
	return s, err
}

func (c *Client) permissionDefaults(ctx context.Context) (*PermissionDefaults, object, error) {
	// Missing settings may disable edits, but must not disable /permission.
	views, writable, _ := c.settingViews(ctx)
	view := views["permission"]
	refs, node, revision := settingSchema(view, "defaultPreset")
	stored := obj(view["value"])["defaultPreset"]
	s := &PermissionDefaults{
		Revision: revision,
		Writable: writable && view["writable"] != false && editableSetting(node) &&
			(node["type"] == "string" || node["type"] == "union"),
	}
	raw, err := c.Call(ctx, "permissionPresets/catalog", nil)
	if err != nil {
		// Older clients could persist the session-only Auto preset. The Host
		// then fails to build its catalog. Other failures are not reset requests.
		problem, ok := errors.AsType[*RemoteError](err)
		if stored == "auto" && ok && (problem.Code == "internal" || problem.Code == "gateway/internal") &&
			strings.Contains(problem.Message, `permission: unknown default preset "auto"`) {
			s.InvalidDefault = true
			s.Writable = s.Writable && obj(view["user"])["defaultPreset"] == "auto"
			return s, view, nil
		}
		return nil, nil, errProfileUnavailable
	}
	catalog := obj(raw)
	s.Options = permissionOptions(catalog["options"])
	s.DefaultPreset = str(catalog["defaultPreset"])
	if s.DefaultPreset == "" || privacy.UnsafeLabel(s.DefaultPreset) || len(s.Options) == 0 {
		return nil, nil, errProfileUnavailable
	}
	// An explicitly empty defaultOptions list forbids all defaults. Only
	// catalogs predating this field fall back to the session options.
	defaults, present := catalog["defaultOptions"]
	if !present {
		defaults = catalog["options"]
	}
	for _, option := range permissionOptions(defaults) {
		if option.Value != "auto" && refs.accepts(node, option.Value) {
			s.DefaultOptions = append(s.DefaultOptions, option)
		}
	}
	if stored != nil && stored != s.DefaultPreset {
		s.Writable = false
	}
	return s, view, nil
}

func (c *Client) SetPermissionDefault(ctx context.Context, revision int64, value string, reset bool) (*PermissionDefaults, error) {
	current, _, err := c.permissionDefaults(ctx)
	if err != nil {
		return nil, err
	}
	if !current.Writable {
		return nil, errProfileReadOnly
	}
	if current.Revision != revision {
		return nil, errSettingConflict
	}
	if reset != current.InvalidDefault || reset && value != "" {
		return nil, errSettingRejected
	}
	op := object{"op": "unset", "path": []string{"defaultPreset"}}
	if !reset {
		allowed := slices.ContainsFunc(current.DefaultOptions, func(o PermissionPreset) bool { return o.Value == value })
		if value == current.DefaultPreset || !allowed {
			return nil, errSettingRejected
		}
		op["op"], op["value"] = "set", value
	}
	ack, err := c.mutateRuntime(ctx, "permission", revision, []object{op})
	if err != nil {
		return nil, err
	}
	next, view, err := c.permissionDefaults(ctx)
	if err != nil || !verifiedRevision(ack, "permission", revision, next.Revision) || next.InvalidDefault {
		return nil, errSettingUnverified
	}
	user := obj(view["user"])
	saved, present := user["defaultPreset"]
	effective := obj(view["value"])["defaultPreset"]
	if user == nil || (effective != nil && effective != next.DefaultPreset) ||
		(reset && (present || next.DefaultPreset == "auto")) ||
		(!reset && (saved != value || effective != value)) {
		return nil, errSettingUnverified
	}
	return next, nil
}
