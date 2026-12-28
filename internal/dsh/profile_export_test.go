package dsh

import (
	"reflect"
	"testing"

	"github.com/Swkings/dsh-Go/internal/share"
)

func TestProfileExportOnlyReviewedSettings(t *testing.T) {
	theme := profileView("ui-theme", "fontSize")
	theme["user"] = object{"fontSize": 16, "preference": "custom", "codeFontSize": 14}
	dict := obj(obj(theme["schema"])["dict"])
	dict["codeFontSize"] = dict["fontSize"]
	dict["preference"] = object{"type": "string"}
	theme["secrets"] = []any{object{"path": []any{"codeFontSize"}}}
	other := profileView("ui-conversation", "maxConcurrentFileUploads")
	other["user"] = object{"maxConcurrentFileUploads": 30}
	unknown := profileView("custom", "fontSize")
	unknown["user"] = object{"fontSize": 16}
	defaultOnly := profileView("ui-workspace", "recentViewLimit")
	c := profileClient(t, func(method string, args object) object {
		if method != "settings/describe" {
			t.Fatal("unexpected write")
		}
		return object{"ok": true, "value": object{"writable": false, "namespaces": []any{theme, other, unknown, defaultOnly}}}
	})
	fields, err := c.ProfileSettings(t.Context())
	want := []share.ProfileSetting{{Namespace: "ui-theme", Field: "fontSize", Value: float64(16)}}
	if err != nil || !reflect.DeepEqual(fields, want) {
		t.Fatal("only user overrides may cross the export boundary", err)
	}
}
