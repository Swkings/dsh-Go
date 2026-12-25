package workshop

import "encoding/json"

// OverlayAnimation resolves the selected, locally verified sprite. The native
// window receives one sheet and its numeric layout, never a URL or file path.
func (l *Library) OverlayAnimation(dir, mood string, size int, paused bool) ([]byte, []byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.init(); err != nil {
		return nil, nil, err
	}
	s, err := load(dir)
	if err != nil {
		return nil, nil, err
	}
	key := "pet/" + s.Active["pet"]
	entry, ok := l.entry(s, key)
	if !ok {
		return nil, nil, missing
	}
	pet, err := l.local(dir, s, key, entry.SHA)
	if err != nil {
		return nil, nil, err
	}
	a := pet.overlayMood(mood)
	spec := fields(a, "frameW frameH cols")
	spec["canvas"], spec["box"], spec["frames"] = pet.manifest["canvas"], a["box"], a["frames"]
	spec["loop"], spec["pixelArt"] = a["loop"] != false, pet.manifest["pixelArt"] != false
	spec["size"], spec["paused"] = size, paused
	spec["mood"] = mood
	data, err := json.Marshal(spec)
	return data, pet.assets[str(a["sheet"])], err
}

func (p *pack) overlayMood(mood string) object {
	animations := obj(p.manifest["animations"])
	if mood == "working" {
		for _, tier := range list(obj(p.manifest["tiers"])["working"]) {
			if num(obj(tier)["min"]) == 1 {
				return obj(animations[str(obj(tier)["anim"])])
			}
		}
	}
	states := obj(p.manifest["states"])
	names := list(states[mood])
	if len(names) == 0 {
		names = list(states["idle"])
	}
	return obj(animations[str(names[0])])
}
