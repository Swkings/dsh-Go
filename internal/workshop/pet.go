package workshop

import (
	"image"
	"regexp"
	"strings"
	"unicode/utf8"
)

func whole(v any, min, max int) bool {
	n, ok := v.(float64)
	return ok && n >= float64(min) && n <= float64(max) && float64(int(n)) == n
}

var slug = regexp.MustCompile("[^a-z0-9]+")

func petID(id string) string {
	if len(id) <= 48 && identifier.MatchString(id) {
		return id
	}
	s := strings.Trim(slug.ReplaceAllString(strings.ToLower(id), "-"), "-")
	if len(s) > 32 {
		s = strings.TrimRight(s[:32], "-")
	}
	if s == "" {
		s = "pet"
	}
	return s + "-" + digest([]byte(id))[:8]
}

func rect(m object) object {
	if _, ok := m["x"].(float64); !ok {
		return nil
	}
	if _, ok := m["y"].(float64); !ok || num(m["w"]) <= 0 || num(m["h"]) <= 0 {
		return nil
	}
	return fields(m, "x y w h")
}

// Project the public pack schema before storing or exporting. In particular
// arbitrary nested attributes and local receipts never leave the archive.
func (p *pack) pet(read reader) error {
	raw := p.manifest
	m := fields(raw, "schema id name author license source pixelArt scale")
	m["id"] = petID(str(raw["id"]))
	if raw["scale"] == nil {
		m["scale"] = float64(1)
	}
	scale := num(m["scale"])
	c := obj(raw["canvas"])
	box := rect(obj(raw["contentBox"]))
	if !whole(m["scale"], 1, 4096) || !whole(c["w"], 1, 1<<30) || !whole(c["h"], 1, 1<<30) || box == nil {
		return badPack
	}
	m["canvas"], m["contentBox"] = fields(c, "w h"), box
	for section, keys := range map[string]string{"anchor": "x baseline", "roam": "anim faces facing flip", "sleep": "afterMs"} {
		if v := obj(raw[section]); v != nil {
			m[section] = fields(v, keys)
		}
	}
	animations := object{}
	dims := map[string]image.Point{}
	budget := 48 << 20
	for name, item := range obj(raw["animations"]) {
		a := obj(item)
		sheet := str(a["sheet"])
		if len(sheet) > 255 || utf8.RuneCountInString(sheet) > 120 || strings.HasPrefix(sheet, ".") || strings.ContainsAny(sheet, "/\\:\x00") || !strings.HasSuffix(strings.ToLower(sheet), ".png") {
			return badPack
		}
		if _, ok := dims[sheet]; !ok {
			if len(dims) >= 64 {
				return badPack
			}
			b, err := read(sheet, min(budget, 8<<20))
			if err != nil {
				return badPack
			}
			img, err := decodePNG(b, 4096)
			if err != nil {
				return err
			}
			budget -= len(b)
			dims[sheet] = img.Bounds().Size()
			p.assets[sheet] = b
		}
		box := rect(obj(a["box"]))
		fw, fh, cols := int(num(a["frameW"])), int(num(a["frameH"])), int(num(a["cols"]))
		if !whole(a["frameW"], 1, 4096) || !whole(a["frameH"], 1, 4096) || !whole(a["cols"], 1, 4096) || box == nil ||
			fw != int(float32(num(box["w"]))*float32(scale)) || fh != int(float32(num(box["h"]))*float32(scale)) ||
			cols > dims[sheet].X/fw || len(list(a["frames"])) == 0 {
			return badPack
		}
		var frames []any
		for _, v := range list(a["frames"]) {
			f := obj(v)
			if !whole(f["i"], 0, 1<<30) || !whole(f["ms"], 1, 1<<30) || int(num(f["i"]))/cols >= dims[sheet].Y/fh {
				return badPack
			}
			frames = append(frames, fields(f, "i ms"))
		}
		out := fields(a, "sheet frameW frameH cols loop")
		out["box"], out["frames"] = box, frames
		animations[name] = out
	}
	m["animations"] = animations
	known := func(v any) bool { s, ok := v.(string); return ok && animations[s] != nil }
	for _, key := range []string{"states", "reactions"} {
		values := obj(raw[key])
		for _, v := range values {
			if key == "reactions" && known(v) {
				continue
			}
			if list(v) == nil {
				return badPack
			}
			for _, name := range list(v) {
				if !known(name) {
					return badPack
				}
			}
		}
		if values != nil {
			m[key] = values
		}
	}
	if len(list(obj(m["states"])["idle"])) == 0 {
		return badPack
	}
	if anim := obj(raw["roam"])["anim"]; anim != nil && !known(anim) {
		return badPack
	}
	tiers := object{}
	for state, v := range obj(raw["tiers"]) {
		var items []any
		for _, x := range list(v) {
			if !known(obj(x)["anim"]) {
				return badPack
			}
			items = append(items, fields(obj(x), "min anim"))
		}
		tiers[state] = items
	}
	if len(tiers) > 0 {
		m["tiers"] = tiers
	}
	if timing := obj(raw["timings"]); timing != nil {
		t := fields(timing, "wakeMs")
		for _, key := range []string{"minDisplay", "autoReturn", "playMs"} {
			if vals := obj(timing[key]); vals != nil {
				out := object{}
				for k, v := range vals {
					if num(v) > 0 {
						out[k] = v
					}
				}
				t[key] = out
			}
		}
		m["timings"] = t
	}
	if hits := obj(raw["hitBoxes"]); hits != nil {
		out := object{}
		for _, k := range []string{"default", "wide", "sleeping"} {
			if v := rect(obj(hits[k])); v != nil {
				out[k] = v
			}
		}
		for _, k := range []string{"wideAnims", "sleepingAnims"} {
			var items []any
			for _, v := range list(hits[k]) {
				if known(v) {
					items = append(items, v)
				}
			}
			if len(items) > 0 {
				out[k] = items
			}
		}
		by := object{}
		for k, v := range obj(hits["byAnim"]) {
			if r := rect(obj(v)); r != nil {
				by[k] = r
			}
		}
		if len(by) > 0 {
			out["byAnim"] = by
		}
		m["hitBoxes"] = out
	}
	if pool := raw["idlePool"]; pool != nil {
		items := list(pool)
		if items == nil {
			items = list(obj(pool)["anims"])
		}
		var idle []any
		for _, v := range items {
			if !known(obj(v)["anim"]) {
				return badPack
			}
			idle = append(idle, fields(obj(v), "anim ms weight"))
		}
		if len(idle) > 0 {
			m["idlePool"] = object{"anims": idle, "everyMs": fields(obj(obj(pool)["everyMs"]), "mean min max")}
		}
	}
	bonus := object{}
	for k, v := range obj(raw["bonus"]) {
		names := list(obj(v)["anims"])
		for _, name := range names {
			if !known(name) {
				return badPack
			}
		}
		bonus[k] = object{"anims": names, "chance": num(obj(v)["chance"])}
	}
	if len(bonus) > 0 {
		m["bonus"] = bonus
	}
	p.manifest = m
	return nil
}
