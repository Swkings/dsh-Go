package tavern

import (
	"encoding/json"
	"math"
)

func packTimerTruthy(value any) bool {
	if number, ok := value.(json.Number); ok {
		return worldNumber(number) != 0
	}
	return worldTruthy(value)
}

func packTimerEnd(end float64) any {
	if math.IsNaN(end) || math.IsInf(end, 0) {
		return nil
	}
	return end
}

func (t *worldTimers) checkPackTimers(item *worldItem) {
	count := float64(t.count)
	row := item.pack.row
	for _, kind := range []string{"sticky", "cooldown"} {
		timer, ok := row[kind].(storyObject)
		if !ok {
			continue
		}
		start, end := worldNumber(timer["start"]), worldNumber(timer["end"])
		reset := count <= start && !packTimerTruthy(timer["protected"])
		if !reset && !(count >= end) {
			if kind == "sticky" {
				item.sticky = true
			} else {
				item.cooldown = true
			}
			continue
		}
		delete(row, kind)
		t.packChanged = true
		if !reset && kind == "sticky" && packTimerTruthy(timer["cooldownOnStickyEnd"]) {
			// Inactive intervals and content upgrades never restart the
			// original timer. A protected cooldown starts at the old deadline.
			until := end + worldNumber(timer["cooldownOnStickyEnd"])
			if !(count >= until) {
				row["cooldown"] = storyObject{
					"start": end, "end": packTimerEnd(until), "protected": true,
					"triggeredHash": timer["triggeredHash"], "triggeredVersion": timer["triggeredVersion"],
				}
				item.cooldown = true
				return
			}
		}
	}
}

func (t *worldTimers) admitPackWorld(item *worldItem) {
	p := item.pack
	if p.row == nil {
		p.row = t.packEntry(p.source)
	}
	for _, kind := range []string{"sticky", "cooldown"} {
		duration := item.Sticky
		if kind == "cooldown" {
			duration = item.Cooldown
		}
		if !worldTruthy(duration) || p.row[kind] != nil {
			continue
		}
		timer := storyObject{
			"start": t.count, "end": packTimerEnd(float64(t.count) + worldNumber(duration)), "protected": false,
			"triggeredHash": item.hash, "triggeredVersion": p.source.packVersion,
		}
		if kind == "sticky" && item.raw.values["cooldown"] != nil {
			timer["cooldownOnStickyEnd"] = item.Cooldown
		}
		p.row[kind] = timer
		t.packChanged = true
	}
	if last, ok := storyInt(p.row["lastMessageCount"]); !ok || last != int64(t.count) {
		_, count := t.previous(item)
		p.row["matches"], p.row["lastMessageCount"] = count+1, t.count
		t.packChanged = true
	}
}
