// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_model.dart and dsh_ui_bind.dart. See THIRD_PARTY_NOTICES.md.

package dsh

import (
	"encoding/base64"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/Swkings/dsh-Go/internal/privacy"
)

// A binding can fill display values, never the component tree. A value
// inserted from panel data is not another template.
func (p *pluginProjection) pick(out, raw object, kind, fields string, bound bool) {
	for _, key := range strings.Fields(fields) {
		v, ok := raw[key]
		if !ok || p.room < 0 || key == "type" && obj(v) != nil {
			continue
		}
		shape := kind + "." + key
		switch {
		case key == "style" || key == "spans":
			shape = "style"
		case kind == "chart" || kind == "point":
			shape = "point"
		}
		out[key] = p.value(v, shape, bound, 0)
	}
}

var pluginRecord = map[string]string{
	"list.items":         "title subtitle trailing icon tone",
	"gallery.items":      "src alt caption",
	"keyValue.items":     "label name value tone",
	"steps.items":        "label title status detail",
	"compare.items":      "title badge rows",
	"compare.items.rows": "label name value",
	"table.columns":      "label align",
	"style":              "text size color weight italic mono underline strike background card padding gap columns dividers align",
	"point":              "type kind axis name label values value points data x y z r size start from begin date end to finish due days duration done percent progress milestone phase stage title group category task step amount count total isTotal min low lower whiskerLow q1 p25 lowerQuartile median med q2 p50 q3 p75 upperQuartile max high upper whiskerHigh outliers o h l c t v open close time volume vol",
}

func pluginMissing(shape string, level int) any {
	switch shape {
	case "keyValue.items", "list.items", "gallery.items", "table.rows", "steps.items", "compare.items":
		if level == 0 {
			return []any{}
		}
	case "point", "progress.value", "progress.max", "metric.trend":
		return nil
	}
	return "—"
}

func (p *pluginProjection) value(raw any, shape string, bound bool, level int) any {
	p.room--
	if p.room < 0 || level > 64 {
		return nil
	}
	switch v := raw.(type) {
	case object:
		// Only an exact, unbound v2 formula object is executable. The SDK
		// does not accept the formatting keys of chat's extended grammar.
		if expr, ok := v["="]; ok && len(v) == 1 && p.v2 && !bound {
			if n, valid := pluginFormula(str(expr), p.data); valid {
				return n
			}
			p.invalidFormula = true
			return pluginMissing(shape, level)
		}
		if path, ok := v["$"].(string); ok && len(v) == 1 && !bound {
			var val any
			if !privatePluginPath(path) {
				val = pluginBinding(p.data, path)
			}
			if val == nil {
				return pluginMissing(shape, level)
			}
			return p.value(val, shape, true, level)
		}
		if (shape == "keyValue.items" || shape == "compare.items.rows") && level == 0 {
			if len(v) > 24 {
				return nil
			}
			rows := make([]any, 0, len(v))
			for _, k := range slices.Sorted(maps.Keys(v)) {
				rows = append(rows, []any{k, v[k]})
			}
			return p.value(rows, shape, bound, level)
		}
		fields, ok := pluginRecord[shape]
		if !ok {
			return nil
		}
		out := object{}
		p.pick(out, v, shape, fields, bound)
		if privatePluginLabel(out["label"]) || privatePluginLabel(out["name"]) || privatePluginLabel(out["title"]) {
			return nil
		}
		return out
	case []any:
		switch shape {
		case "keyValue.items", "compare.items.rows", "table.rows", "point":
		case "style", "metric.trend", "table.columns", "list.items", "steps.items", "compare.items", "gallery.items", "style.columns":
			if level != 0 {
				return nil
			}
		default:
			return nil
		}
		if len(v) > p.room {
			p.room = -1
			return nil
		}
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = p.value(x, shape, bound, level+1)
			if p.room < 0 {
				return nil
			}
		}
		if level == 1 && len(out) > 1 && (shape == "keyValue.items" || shape == "compare.items.rows") {
			if privatePluginLabel(out[0]) {
				out[1] = nil
			}
			return out[:2]
		}
		return out
	case string:
		p.room -= len(v)
		if strings.HasSuffix(shape, ".src") {
			return pluginBitmap(v)
		}
		if p.room < 0 || privacy.Sensitive(v) || strings.Contains(v, "://") || strings.Contains(v, "<dsh-note>") {
			return "••••••"
		}
		return v
	default:
		return v
	}
}

func privatePluginLabel(label any) bool {
	s := str(label)
	return s == "••••••" || s != "" && privacy.Sensitive(strings.TrimSpace(s)+":")
}

func privatePluginPath(path string) bool {
	for _, segment := range strings.FieldsFunc(path, func(r rune) bool { return r == '.' || r == '[' || r == ']' }) {
		if privatePluginLabel(segment) {
			return true
		}
	}
	return false
}

func pluginBitmap(src string) any {
	mime, payload, ok := strings.Cut(src, ",")
	if !ok {
		return nil
	}
	header := strings.ToLower(mime)
	if header == "data:image/jpg;base64" {
		header = "data:image/jpeg;base64"
	}
	switch header {
	case "data:image/png;base64", "data:image/jpeg;base64", "data:image/gif;base64", "data:image/webp;base64":
		payload = strings.Join(strings.Fields(payload), "")
		image, err := base64.StdEncoding.Strict().DecodeString(payload)
		if err == nil && header == "data:"+http.DetectContentType(image)+";base64" {
			return header + "," + payload
		}
	}
	return nil
}
