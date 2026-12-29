// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_bind.dart. See THIRD_PARTY_NOTICES.md.

package dsh

import (
	"regexp"
	"strconv"
	"strings"
)

var pluginBindingStep = regexp.MustCompile(`^(?:\.([^.\[\]]+)|\[([0-9]+)\])`)

// SDK paths start at data and allow at most 16 steps. Bound objects are
// terminal values, never another template to evaluate.
func pluginBinding(data any, path string) any {
	path, ok := strings.CutPrefix(path, "data")
	if !ok {
		return nil
	}
	for n := 0; path != ""; n++ {
		if n == 16 {
			return nil
		}
		step := pluginBindingStep.FindStringSubmatch(path)
		if step == nil {
			return nil
		}
		path = path[len(step[0]):]
		key := step[1]
		if step[2] != "" {
			i, err := strconv.ParseInt(step[2], 10, 64)
			if err != nil {
				return nil
			}
			key = strconv.FormatInt(i, 10)
		}
		switch current := data.(type) {
		case map[string]any:
			data = current[key]
		case []any:
			i, err := strconv.Atoi(key)
			if err != nil || i < 0 || i >= len(current) {
				return nil
			}
			data = current[i]
		default:
			return nil
		}
	}
	return data
}
