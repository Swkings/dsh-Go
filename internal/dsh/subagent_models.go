package dsh

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"unicode/utf16"
)

const subagentModelsNS = "subagent-model-selection-settings"

var errSubagentCatalog = errors.New("settings/subagent-catalog")

type SubagentRoute struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type SubagentCandidate struct {
	Route        SubagentRoute `json:"route"`
	ProviderName string        `json:"providerName"`
	ModelName    string        `json:"modelName"`
}

type SubagentModels struct {
	Available          bool                `json:"available"`
	Revision           int64               `json:"revision"`
	Enabled            bool                `json:"enabled"`
	Writable           bool                `json:"writable"`
	AllowedModels      []SubagentRoute     `json:"allowedModels"`
	Catalog            []SubagentCandidate `json:"catalog"`
	CatalogUnavailable bool                `json:"catalogUnavailable"`
}

type subagentModelState struct {
	SubagentModels
	view                   object
	refs                   profileSchema
	array, provider, model object
}

func modelLength(node object, length int) bool {
	meta := obj(node["meta"])
	min, _ := meta["min"].(float64)
	max, limited := meta["max"].(float64)
	return float64(length) >= min && (!limited || float64(length) <= max)
}

func (s *subagentModelState) accepts(route SubagentRoute) bool {
	valid := func(node object, id string) bool {
		return id != "" && providerLabel(id) && s.refs.accepts(node, id) && modelLength(node, len(utf16.Encode([]rune(id))))
	}
	return valid(s.provider, route.Provider) && valid(s.model, route.Model)
}

func (c *Client) subagentModels(ctx context.Context) (*subagentModelState, error) {
	views, writable, err := c.settingViews(ctx)
	if err != nil {
		return nil, err
	}
	view := views[subagentModelsNS]
	s := &subagentModelState{view: view}
	if view == nil {
		return s, nil
	}
	refs, enabled, rev := settingSchema(view, "enabled")
	_, array, _ := settingSchema(view, "allowedModels")
	item := refs.resolve(array["inner"])
	dict := obj(item["dict"])
	s.refs, s.array, s.provider, s.model = refs, array, refs.resolve(dict["provider"]), refs.resolve(dict["model"])
	value := obj(view["value"])
	routes, ok := value["allowedModels"].([]any)
	if rev > 1<<53-1 || enabled["type"] != "boolean" || !refs.accepts(enabled, value["enabled"]) ||
		!ok || !editableSetting(array) || array["type"] != "array" || !modelLength(array, len(routes)) ||
		!editableSetting(item) || item["type"] != "object" ||
		!editableSetting(s.provider) || s.provider["type"] != "string" ||
		!editableSetting(s.model) || s.model["type"] != "string" {
		return nil, errProfileUnavailable
	}
	s.Available, s.Revision, s.Enabled = true, rev, value["enabled"] == true
	s.Writable = writable && subagentWritable(view, "enabled", "allowedModels", "defaultModel")
	seen := map[SubagentRoute]bool{}
	for _, raw := range routes {
		row := obj(raw)
		route := SubagentRoute{str(row["provider"]), str(row["model"])}
		// Replacing the whole array must not silently drop a future route field.
		if len(row) != 2 || seen[route] || !s.accepts(route) {
			return nil, errProfileUnavailable
		}
		s.AllowedModels = append(s.AllowedModels, route)
		seen[route] = true
	}
	return s, nil
}

func (s *subagentModelState) readCatalog(ctx context.Context, c *Client) {
	result, err := c.Call(ctx, "models/catalog", nil)
	groups, ok := obj(result)["groups"].([]any)
	if err != nil || !ok {
		s.CatalogUnavailable = true
		return
	}
	seen := map[SubagentRoute]bool{}
	display := func(raw any, id string) string {
		if label := str(raw); label != "" && providerLabel(label) {
			return label
		}
		return id
	}
	for _, raw := range groups {
		group := obj(raw)
		for _, item := range list(group["models"]) {
			model := obj(item)
			route := SubagentRoute{str(group["id"]), str(model["id"])}
			if seen[route] || !s.accepts(route) {
				continue
			}
			seen[route] = true
			s.Catalog = append(s.Catalog, SubagentCandidate{route, display(group["name"], route.Provider), display(model["name"], route.Model)})
		}
	}
}

func (c *Client) ReadSubagentModels(ctx context.Context, includeCatalog bool) (*SubagentModels, error) {
	s, err := c.subagentModels(ctx)
	if err != nil {
		return nil, err
	}
	if s.Available && (s.Enabled || includeCatalog) {
		s.readCatalog(ctx, c)
	}
	return &s.SubagentModels, nil
}

func (s *subagentModelState) operation(key string, value any) object {
	if reflect.DeepEqual(value, inheritedSetting(s.view, key)) {
		return object{"op": "unset", "path": []string{key}}
	}
	return object{"op": "set", "path": []string{key}, "value": value}
}

// Never accept a replacement array from the WebView. A user may remove an
// unavailable route, but additions must still exist in this Host's catalog.
func (c *Client) EditSubagentModels(ctx context.Context, revision int64, kind string, route SubagentRoute) (*SubagentModels, error) {
	s, err := c.subagentModels(ctx)
	if err != nil {
		return nil, err
	}
	if !s.Available || s.Revision != revision {
		return nil, errSettingConflict
	}
	if !s.Writable {
		return nil, errProfileReadOnly
	}
	next, enabled := s.AllowedModels, s.Enabled
	var ops []object
	switch kind {
	case "enable", "disable":
		enabled = kind == "enable"
		if route != (SubagentRoute{}) || enabled == s.Enabled || enabled && len(next) == 0 {
			return nil, errSettingRejected
		}
		ops = append(ops, s.operation("enabled", enabled))
	case "add", "remove":
		i := slices.Index(next, route)
		if kind == "remove" {
			if !enabled || i < 0 || len(next) == 1 {
				return nil, errSettingRejected
			}
			next = slices.Delete(next, i, i+1)
		} else {
			if i >= 0 || !enabled && len(next) > 0 || !s.accepts(route) {
				return nil, errSettingRejected
			}
			s.readCatalog(ctx, c)
			if s.CatalogUnavailable {
				return nil, errSubagentCatalog
			}
			if !slices.ContainsFunc(s.Catalog, func(choice SubagentCandidate) bool { return choice.Route == route }) {
				return nil, errSettingConflict
			}
			if !enabled {
				// The first pick is a single revision-checked mutation of both fields.
				enabled = true
				ops = append(ops, object{"op": "set", "path": []string{"enabled"}, "value": true})
			}
			next = append(next, route)
		}
		if !modelLength(s.array, len(next)) {
			return nil, errSettingRejected
		}
		values := make([]any, len(next))
		for i, item := range next {
			values[i] = object{"provider": item.Provider, "model": item.Model}
		}
		ops = append(ops, s.operation("allowedModels", values))
	default:
		return nil, errSettingRejected
	}
	receipt, err := c.mutateRuntime(ctx, subagentModelsNS, revision, ops)
	if err != nil {
		return nil, err
	}
	after, err := c.subagentModels(ctx)
	if err != nil || !verifiedRevision(receipt, subagentModelsNS, revision, after.Revision) ||
		!after.Available || after.Enabled != enabled || !slices.Equal(after.AllowedModels, next) {
		return nil, errSettingUnverified
	}
	if enabled {
		after.readCatalog(ctx, c)
	}
	return &after.SubagentModels, nil
}
