package dsh

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/Swkings/dsh-Go/internal/share"
)

var (
	errProfileUnavailable = errors.New("profile/unavailable")
	errProfileReadOnly    = errors.New("profile/read-only")
	errProfileStale       = errors.New("profile/stale")
	errProfileSelection   = errors.New("profile/selection")
)

type ProfileChange struct {
	ID        string   `json:"id"`
	Namespace string   `json:"namespace"`
	Path      []string `json:"path"`
	Current   any      `json:"current"`
	Value     any      `json:"value"`
}

type ProfileResult struct {
	Namespace string `json:"namespace"`
	Status    string `json:"status"`
	Count     int    `json:"count"`
}

type profileItem struct {
	id       string
	setting  share.ProfileSetting
	current  any
	revision int64
}

// Only IDs come back from the UI. The preview never supplies mutation paths,
// values or revisions, and a plan cannot move to a different connection.
type ProfilePlan struct {
	Changes []ProfileChange `json:"changes"`
	Skipped int             `json:"skipped"`

	client *Client
	items  []profileItem
	used   atomic.Bool
}

func (c *Client) PreviewProfile(ctx context.Context, profile *share.Profile) (*ProfilePlan, error) {
	if profile == nil {
		return nil, errProfileSelection
	}
	plan := &ProfilePlan{client: c, Skipped: profile.Skipped, Changes: []ProfileChange{}}
	settings := profile.Settings()
	if len(settings) == 0 {
		return plan, nil
	}
	views, err := c.profileViews(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range settings {
		current, revision, ok := profileField(views[item.Namespace], item)
		if !ok {
			plan.Skipped++
			continue
		}
		if current == item.Value {
			continue
		}
		id := uuid()
		plan.items = append(plan.items, profileItem{id, item, current, revision})
		plan.Changes = append(plan.Changes, ProfileChange{id, item.Namespace, []string{item.Field}, current, item.Value})
	}
	return plan, nil
}

// Each namespace is one atomic Host mutation. A lost response is never a
// reason to resend it or to start a further mutation in this batch.
func (c *Client) ApplyProfile(ctx context.Context, plan *ProfilePlan, ids []string) ([]ProfileResult, error) {
	if plan == nil || plan.client != c || c.life.Err() != nil || plan.used.Load() {
		return nil, errProfileStale
	}
	if len(ids) == 0 || len(ids) > len(plan.items) {
		return nil, errProfileSelection
	}
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	groups := make(map[string][]profileItem)
	var ordered []string
	n := 0
	for _, item := range plan.items {
		if !selected[item.id] {
			continue
		}
		ns := item.setting.Namespace
		if len(groups[ns]) == 0 {
			ordered = append(ordered, ns)
		}
		groups[ns] = append(groups[ns], item)
		n++
	}
	if n != len(ids) {
		return nil, errProfileSelection
	}
	if !plan.used.CompareAndSwap(false, true) {
		return nil, errProfileStale
	}
	views, err := c.profileViews(ctx)
	if err != nil {
		return nil, err
	}
	results := make([]ProfileResult, 0, len(ordered))
	stop, check := false, false
	for _, ns := range ordered {
		status := "skipped"
		if !stop && ctx.Err() == nil && c.life.Err() == nil {
			status = c.applyNamespace(ctx, ns, views[ns], groups[ns])
			stop = status == "unknown"
			check = check || status == "unverified"
		}
		results = append(results, ProfileResult{ns, status, len(groups[ns])})
	}
	if check {
		views, err = c.profileViews(ctx)
		for i, row := range results {
			if row.Status != "unverified" || err != nil {
				continue
			}
			if profileConfirmed(views[row.Namespace], groups[row.Namespace]) {
				results[i].Status = "applied"
			}
		}
	}
	return results, nil
}

func profileConfirmed(view object, items []profileItem) bool {
	for _, item := range items {
		s := item.setting
		current, _, ok := profileField(view, s)
		if !ok || current != s.Value {
			return false
		}
		stored, present := obj(view["user"])[s.Field]
		// Earlier Hosts remove redundant user overrides rather than store
		// another copy of the corresponding base value.
		if !present {
			stored = obj(view["base"])[s.Field]
		}
		if stored != s.Value {
			return false
		}
	}
	return true
}

func (c *Client) applyNamespace(ctx context.Context, ns string, view object, items []profileItem) string {
	ops := make([]object, 0, len(items))
	for _, item := range items {
		current, revision, ok := profileField(view, item.setting)
		if !ok {
			return "rejected"
		}
		if revision != item.revision || current != item.current {
			return "conflict"
		}
		ops = append(ops, object{"op": "set", "path": []string{item.setting.Field}, "value": item.setting.Value})
	}
	_, err := c.Call(ctx, "settings/mutate", object{"ns": ns, "ops": ops, "expectedRevision": items[0].revision})
	if err == nil {
		return "unverified"
	}
	if failure, ok := errors.AsType[*RemoteError](err); ok {
		switch failure.Code {
		case "settings/conflict":
			return "conflict"
		case "settings/rejected":
			return "rejected"
		}
	}
	if EndpointAbsent(err, "settings/mutate") {
		return "rejected"
	}
	return "unknown"
}
