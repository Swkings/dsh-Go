package dsh

import (
	"context"

	"github.com/Swkings/dsh-Go/internal/share"
)

// A read-only connection can still share personal preferences. A host's
// effective value may come from a workspace, so read only the user layer.
func (c *Client) ProfileSettings(ctx context.Context) ([]share.ProfileSetting, error) {
	views, _, err := c.settingViews(ctx)
	if err != nil {
		return nil, err
	}
	var fields []share.ProfileSetting
	for ns, view := range views {
		for field, value := range obj(view["user"]) {
			item := share.ProfileSetting{Namespace: ns, Field: field, Value: value}
			if !item.Accepts(value) {
				continue
			}
			refs, node, _ := settingSchema(view, field)
			if refs.accepts(node, value) {
				fields = append(fields, item)
			}
		}
	}
	share.SortProfileSettings(fields)
	return fields, nil
}
