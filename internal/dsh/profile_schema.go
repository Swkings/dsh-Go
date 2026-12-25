package dsh

import (
	"context"
	"math"
	"regexp"
	"strconv"

	"github.com/Swkings/dsh-Go/internal/share"
)

func (c *Client) profileViews(ctx context.Context) (map[string]object, error) {
	views, writable, err := c.settingViews(ctx)
	if err == nil && !writable {
		return nil, errProfileReadOnly
	}
	return views, err
}

func (c *Client) settingViews(ctx context.Context) (map[string]object, bool, error) {
	result, err := c.Call(ctx, "settings/describe", nil)
	rows, ok := obj(result)["namespaces"].([]any)
	if err != nil || !ok {
		return nil, false, errProfileUnavailable
	}
	views := make(map[string]object)
	for _, raw := range rows {
		v := obj(raw)
		ns := str(v["ns"])
		if _, duplicate := views[ns]; duplicate {
			return nil, false, errProfileUnavailable
		}
		views[ns] = v
	}
	return views, obj(result)["writable"] == true, nil
}

// Schemastery describes built-in fields either inline or by numeric uid.
type profileSchema map[string]any

func (refs profileSchema) resolve(raw any) object {
	if refs == nil {
		return obj(raw)
	}
	if id, ok := integer(raw); ok {
		return obj(refs[strconv.FormatInt(id, 10)])
	}
	return obj(refs[str(raw)])
}

func editableSetting(node object) bool {
	meta := obj(node["meta"])
	return node != nil && meta["hidden"] != true && meta["disabled"] != true && meta["volatile"] != true && (meta["role"] == nil || meta["role"] == "")
}

func (refs profileSchema) accepts(node object, value any) bool {
	if !editableSetting(node) {
		return false
	}
	meta := obj(node["meta"])
	switch v := value.(type) {
	case bool:
		return node["type"] == "boolean"
	case float64:
		if node["type"] != "number" {
			return false
		}
		min, hasMin := meta["min"].(float64)
		max, hasMax := meta["max"].(float64)
		if hasMin && v < min || hasMax && v > max {
			return false
		}
		if step, ok := meta["step"].(float64); ok {
			return step > 0 && math.Mod(v-min, step) == 0
		}
		return true
	case string:
		switch node["type"] {
		case "union":
			for _, raw := range list(node["list"]) {
				opt := refs.resolve(raw)
				if editableSetting(opt) && opt["type"] == "const" && opt["value"] == v {
					return true
				}
			}
		case "string":
			// Explicit callers determine which text fields are editable.
			if meta["pattern"] == nil {
				return true
			}
			source := str(obj(meta["pattern"])["source"])
			match, err := regexp.MatchString(source, v)
			return source != "" && err == nil && match
		}
	}
	return false
}

func settingSchema(view object, field string) (profileSchema, object, int64) {
	rev, ok := integer(view["revision"])
	if !ok || rev < 0 || obj(view["value"]) == nil {
		return nil, nil, 0
	}
	for _, slot := range list(view["secrets"]) {
		path := list(obj(slot)["path"])
		if len(path) == 0 || path[0] == field {
			return nil, nil, 0
		}
	}
	schema := obj(view["schema"])
	refs := profileSchema(obj(schema["refs"]))
	root := schema
	if refs != nil {
		root = refs.resolve(schema["uid"])
	}
	if !editableSetting(root) || root["type"] != "object" {
		return nil, nil, 0
	}
	return refs, refs.resolve(obj(root["dict"])[field]), rev
}

func profileField(view object, item share.ProfileSetting) (any, int64, bool) {
	refs, node, rev := settingSchema(view, item.Field)
	if view["writable"] == false || !refs.accepts(node, item.Value) {
		return nil, 0, false
	}
	current := obj(view["value"])[item.Field]
	user := obj(view["user"])[item.Field]
	if current != nil && !item.Accepts(current) || user != nil && !item.Accepts(user) {
		return nil, 0, false
	}
	return current, rev, true
}
