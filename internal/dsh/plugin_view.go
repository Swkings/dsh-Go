// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_model.dart and dsh_ui_bind.dart. See THIRD_PARTY_NOTICES.md.

package dsh

import (
	"bytes"
	"encoding/json"
)

// The native view is a separate protocol from assistant Markdown. Never
// forward the surrounding tool metadata, the panel data model or invoke args.
func readOnlyPluginView(raw, data any, profile string) object {
	if raw == nil {
		return nil
	}
	var p pluginProjection
	var limit int
	switch profile {
	case "toolCard":
		limit, p.remaining, p.depth, p.children, p.pictures = 8192, 40, 6, 16, 8
		p.spans = 64
	case "panel":
		limit, p.remaining, p.depth, p.children, p.pictures = 32768, 120, 8, 32, 24
		p.spans = 256
		p.data = data
	default:
		return nil
	}
	if source, ok := raw.(string); ok {
		if len(source) > 4*limit || json.Unmarshal([]byte(source), &raw) != nil {
			return nil
		}
	}
	root := obj(raw)
	if root == nil || !pluginSize(root, limit) || p.data != nil && !pluginSize(p.data, limit) {
		return nil
	}
	p.v2 = root["v"] == float64(2) || root["v"] == 2
	// The native bridge caps data and view separately at 32 KiB. Count
	// repeated bindings against the combined budget before expanding them.
	p.room = 2 * limit
	result := p.node(root, 1)
	if result == nil || p.room < 0 || p.remaining < 0 {
		return nil
	}
	if p.invalidFormula {
		result["invalidFormula"] = true
	}
	if p.richTruncated {
		result["richTruncated"] = true
	}
	return result
}

// Check the depth and minimum encoded size before encoding untrusted JSON.
// The SDK counts UTF-8 bytes, without HTML escapes.
func pluginSize(raw any, limit int) bool {
	room := limit
	var fits func(any, int) bool
	fits = func(raw any, depth int) bool {
		if depth > 64 || room < 1 {
			return false
		}
		room--
		switch x := raw.(type) {
		case object:
			for key, v := range x {
				room -= len(key)
				if !fits(v, depth+1) {
					return false
				}
			}
		case []any:
			for _, v := range x {
				if !fits(v, depth+1) {
					return false
				}
			}
		case string:
			room -= len(x)
		}
		return room >= 0
	}
	if !fits(raw, 1) {
		return false
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	return enc.Encode(raw) == nil && b.Len()-1 <= limit
}

type pluginProjection struct {
	data                                              any
	v2, invalidFormula, richTruncated                 bool
	remaining, depth, children, pictures, spans, room int
}

var pluginDisplay = map[string]string{
	"stack": "", "row": "",
	"text": "text tone", "callout": "text tone",
	"metric": "label value caption tone", "progress": "label value max caption tone",
	"list": "items", "keyValue": "items", "steps": "items", "compare": "items",
	"table": "columns rows", "image": "src alt caption aspect",
	"chart": "kind categories series unit caption",
}

var pluginDisplayV2 = map[string]string{
	"grid": "columns", "tabs": "label", "collapsible": "label expanded",
	"accordion": "", "timeline": "", "carousel": "",
	"badge": "text tone", "tag": "text tone", "divider": "", "spacer": "size", "codeBlock": "code language",
	"emptyState": "title icon message", "avatar": "src alt", "gallery": "columns aspect items",
}

func (p *pluginProjection) node(raw object, depth int) object {
	p.remaining--
	if p.remaining < 0 || depth > p.depth || p.room < 0 {
		p.remaining = -1
		return nil
	}
	kind := str(raw["type"])
	fields, ok := pluginDisplay[kind]
	if !ok && p.v2 {
		fields, ok = pluginDisplayV2[kind]
	}
	if !ok {
		return nil
	}
	out := object{"type": kind}
	if kind == "chart" && raw["series"] == nil {
		fields += " values"
	}
	if depth == 1 {
		fields += " title"
		if p.v2 {
			out["v"] = 2
			fields += " accent"
		}
	}
	if p.v2 {
		// A view may display inert content but must not pose as host UI.
		if raw["role"] != nil {
			switch str(p.value(raw["role"], "role", false, 0)) {
			case "system", "approval", "authorization", "dialog", "permission":
				return nil
			}
		}
		switch kind {
		case "text":
			fields += " style"
		case "metric":
			fields += " trend style"
		case "progress":
			fields += " shape"
		case "stack", "row", "callout":
			fields += " style"
		}
	}
	p.pick(out, raw, kind, fields, false)
	switch kind {
	case "chart":
		for _, category := range list(out["categories"]) {
			if privatePluginLabel(category) {
				return nil
			}
		}
	case "text", "callout":
		if out["text"] == nil {
			return nil
		}
		if p.v2 && kind == "text" && raw["spans"] != nil {
			p.pick(out, raw, kind, "spans", false)
		}
	case "gallery":
		if len(list(out["items"])) > p.pictures {
			return nil
		}
	case "metric", "progress":
		if privatePluginLabel(out["label"]) {
			return nil
		}
	case "table":
		for _, col := range list(out["columns"]) {
			if privatePluginLabel(col) || privatePluginLabel(obj(col)["label"]) {
				return nil
			}
		}
	case "stack", "row", "grid", "collapsible":
		children := p.blocks(raw["children"], depth)
		if children == nil {
			return nil
		}
		out["children"] = children
	case "tabs", "accordion", "timeline", "carousel":
		sections := list(raw["items"])
		if len(sections) == 0 || len(sections) > 8 && (kind != "timeline" || len(sections) > 24) {
			return nil
		}
		p.remaining -= len(sections)
		items := make([]any, 0, len(sections))
		for _, item := range sections {
			section := obj(item)
			entry := object{}
			p.pick(entry, section, "section", "label", false)
			if section["children"] != nil {
				children := p.blocks(section["children"], depth)
				if children == nil {
					continue
				}
				entry["children"] = children
			}
			items = append(items, entry)
		}
		if len(items) == 0 {
			return nil
		}
		out["items"] = items
	}
	return out
}

func (p *pluginProjection) blocks(raw any, depth int) []any {
	children := list(raw)
	if children == nil || len(children) > p.children {
		return nil
	}
	out := make([]any, 0, len(children))
	for _, child := range children {
		if node := p.node(obj(child), depth+1); node != nil {
			out = append(out, node)
		}
	}
	if len(out) == 0 && len(children) > 0 {
		return nil
	}
	return out
}
