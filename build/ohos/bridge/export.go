//go:build server && ohos

package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/Swkings/dsh-Go/internal/mobile"
)

// The picker belongs to the native window. Cancelling a page call alone
// must not release its reviewed file while that picker is still open.
func (b *bridge) exporter(document context.Context) mobile.Exporter {
	request := func(action string, name *string) string {
		raw, err := b.requestNative(document, command{Action: action, Value: name})
		var state string
		if err != nil || json.Unmarshal([]byte(raw), &state) != nil {
			return ""
		}
		return state
	}
	return func(name string, write func(string) error) (bool, error) {
		return mobile.StageExport(request("export.cache", nil), name, write, func(string) (bool, error) {
			switch request("export.save", &name) {
			case "saved":
				return true, nil
			case "cancelled":
				return false, nil
			case "share/write":
				return false, errors.New("share/write")
			default:
				return false, errors.New("share/dialog")
			}
		})
	}
}
