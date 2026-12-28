package tavern

import (
	"encoding/base64"
	"path"
	"strings"
)

type cardImageSlot struct {
	holder    storyObject
	key, path string
	data      []byte
	format    string
}

func imageURI(format string, raw []byte) string {
	if format == "jpg" {
		format = "jpeg"
	}
	return "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(raw)
}

func (p *cardExportPlan) resolveImages(dir, themeOwner string, active map[string]composedPack) error {
	// Only a winning reference has a destination in a standalone JSON
	// card. A shadowed asset or an unreferenced file must not ride along.
	var background packReference
	for _, ref := range active[themeOwner].references {
		if ref.kind == "asset" {
			background = ref
			break
		}
	}
	filtered := p.resources[:0]
	found := false
	for _, r := range p.resources {
		if r.Kind == "asset" {
			if r.binding != background.targetBindingID || r.local != background.localID {
				continue
			}
			ext := strings.ToLower(strings.TrimPrefix(path.Ext(r.path), "."))
			if ext == "jpeg" {
				ext = "jpg"
			}
			if ext == "" || plainDraftImage(r.raw) != ext {
				return errPackCardMedia
			}
			r.imageFormat = ext
			r.Required = true
			found = true
		}
		filtered = append(filtered, r)
	}
	if background.resolved && !found {
		return errPackCardMedia
	}
	if len(filtered) == 0 && p.options.Definitions == 0 {
		return errPackCardEmpty
	}
	p.resources = filtered
	needed := map[string]bool{}
	add := func(holder storyObject, key string, hostImage bool) error {
		uri, _ := holder[key].(string)
		local := embeddedDraftPath(uri)
		switch {
		case local != "":
			if !hostImage {
				return errPackCardMedia
			}
			p.hostImages = append(p.hostImages, cardImageSlot{holder: holder, key: key, path: local})
			needed[local] = true
		case strings.HasPrefix(uri, "data:"):
			_, body, ok := strings.Cut(uri, ",")
			if !hostImage || !ok || len(body) > packMaxBytes {
				return errPackCardMedia
			}
			data, err := base64.StdEncoding.DecodeString(body)
			format := plainDraftImage(data)
			if err != nil || format == "" || imageURI(format, data) != uri {
				return errPackCardMedia
			}
			p.hostImages = append(p.hostImages, cardImageSlot{holder: holder, key: key, path: uri, format: format, data: data})
			holder[key] = ""
		case uri == "ccdefault:" || strings.HasPrefix(uri, "embeded://") || strings.HasPrefix(uri, "embedded://") ||
			strings.HasPrefix(uri, "__asset:") || strings.HasPrefix(uri, "file:"):
			return errPackCardMedia
		}
		return nil
	}
	theme, _ := p.own["theme"].(storyObject)
	if found {
		theme["background"] = ""
	} else {
		if err := add(theme, "background", themeOwner == ""); err != nil {
			return err
		}
	}
	fonts, _ := theme["fonts"].(storyObject)
	for key := range fonts {
		if err := add(fonts, key, false); err != nil {
			return err
		}
	}
	assets := packRows(p.data["assets"])
	for _, member := range packRows(p.own["cast"]) {
		if err := add(member, "sprites", true); err != nil {
			return err
		}
		card, _ := member["card"].(storyObject)
		assets = append(assets, packRows(card["assets"])...)
	}
	for _, asset := range assets {
		if err := add(asset, "uri", true); err != nil {
			return err
		}
	}
	p.options.CardMedia = len(p.hostImages) > 0
	if len(needed) == 0 {
		return nil
	}
	available, err := draftMedia(dir, "", nil)
	if err != nil {
		return errPackCardMedia
	}
	var ids []string
	for _, item := range available {
		if needed[item.path] {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) != len(needed) {
		return errPackCardMedia
	}
	chosen, err := draftMedia(dir, "", ids)
	if err != nil {
		return errPackCardMedia
	}
	known := map[string]draftAsset{}
	for _, item := range chosen {
		known[item.path] = item
	}
	for i := range p.hostImages {
		slot := &p.hostImages[i]
		if slot.data != nil {
			continue
		}
		item := known[slot.path]
		slot.data, slot.format = item.data, item.Format
	}
	return nil
}

func (p *cardExportPlan) embedImages(chosen []cardExportResource, result *PackCardPreview) error {
	copied := map[string]string{}
	size := 0
	for _, slot := range p.hostImages {
		size += base64.StdEncoding.EncodedLen(len(slot.data))
		if size > packMaxBytes {
			return errPackLimit
		}
		if copied[slot.path] == "" {
			copied[slot.path] = imageURI(slot.format, slot.data)
		}
		slot.holder[slot.key] = copied[slot.path]
	}
	result.Images = len(copied)
	for _, r := range chosen {
		if r.Kind != "asset" {
			continue
		}
		size += base64.StdEncoding.EncodedLen(len(r.raw))
		if size > packMaxBytes {
			return errPackLimit
		}
		theme := p.own["theme"].(storyObject)
		theme["background"] = imageURI(r.imageFormat, r.raw)
		result.Images++
	}
	return nil
}
