package tavern

import (
	"encoding/base64"
	"path"
	"slices"
	"strconv"
	"strings"
)

type cardImageSlot struct {
	holder    storyObject
	key, path string
	data      []byte
	format    string
}

func imagePrefix(format string) string {
	if format == "jpg" {
		format = "jpeg"
	}
	return "data:image/" + format + ";base64,"
}

func imageURI(format string, raw []byte) string {
	return imagePrefix(format) + base64.StdEncoding.EncodeToString(raw)
}

// Keep the binding in the identity, even when two packs declare the same
// local id. Only references under the winning subtree have a destination.
func (p *cardExportPlan) resolvePackImages(winners map[string]string, active map[string]composedPack) error {
	refs := map[string]packReference{}
	for _, field := range []string{"theme", "cast"} {
		for _, ref := range active[winners[field]].references {
			if ref.kind == "asset" && strings.HasPrefix(ref.pointer, "/"+field+"/") {
				refs[ref.pointer] = ref
			}
		}
	}
	type imageID struct{ binding, local string }
	slots := map[imageID][]cardImageSlot{}
	bind := func(ptr string, holder storyObject, key string) error {
		ref, ok := refs[ptr]
		if !ok {
			return errPackCardMedia
		}
		id := imageID{ref.targetBindingID, ref.localID}
		slots[id] = append(slots[id], cardImageSlot{holder: holder, key: key})
		holder[key] = ""
		return nil
	}
	if _, ok := refs["/theme/background"]; ok {
		if err := bind("/theme/background", p.own["theme"].(storyObject), "background"); err != nil {
			return err
		}
	}
	if winners["cast"] != "" {
		for i, member := range packRows(p.own["cast"]) {
			base := "/cast/" + strconv.Itoa(i)
			if _, ok := refs[base+"/sprites"]; ok || member["sprites"] != nil && member["sprites"] != "" {
				if err := bind(base+"/sprites", member, "sprites"); err != nil {
					return err
				}
			}
			card := member["card"].(storyObject)
			for j, asset := range packRows(card["assets"]) {
				if err := bind(base+"/card/assets/"+strconv.Itoa(j)+"/uri", asset, "uri"); err != nil {
					return err
				}
			}
		}
	}

	filtered := p.resources[:0]
	for _, r := range p.resources {
		if r.Kind == "asset" {
			id := imageID{r.binding, r.local}
			r.imageSlots = slots[id]
			if len(r.imageSlots) == 0 {
				continue
			}
			delete(slots, id)
			ext := strings.ToLower(strings.TrimPrefix(path.Ext(r.path), "."))
			if ext == "jpeg" {
				ext = "jpg"
			}
			if ext == "" || plainDraftImage(r.raw) != ext {
				return errPackCardMedia
			}
			r.imageFormat = ext
			r.Required = true
			r.ImageUse = "cast"
			if slices.ContainsFunc(r.imageSlots, func(slot cardImageSlot) bool { return slot.key == "background" }) {
				r.ImageUse = "background"
				if len(r.imageSlots) > 1 {
					r.ImageUse = "shared"
				}
			}
		}
		filtered = append(filtered, r)
	}
	if len(slots) > 0 {
		return errPackCardMedia
	}
	if len(filtered) == 0 && p.options.Definitions == 0 {
		return errPackCardEmpty
	}
	p.resources = filtered
	return nil
}

func (p *cardExportPlan) resolveImages(dir string, winners map[string]string, active map[string]composedPack) error {
	if err := p.resolvePackImages(winners, active); err != nil {
		return err
	}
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
	if err := add(theme, "background", winners["theme"] == ""); err != nil {
		return err
	}
	fonts, _ := theme["fonts"].(storyObject)
	for key := range fonts {
		if err := add(fonts, key, false); err != nil {
			return err
		}
	}
	assets := packRows(p.data["assets"])
	if winners["cast"] == "" {
		for _, member := range packRows(p.own["cast"]) {
			if err := add(member, "sprites", true); err != nil {
				return err
			}
			card, _ := member["card"].(storyObject)
			assets = append(assets, packRows(card["assets"])...)
		}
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
		size += len(imagePrefix(slot.format)) + base64.StdEncoding.EncodedLen(len(slot.data))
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
		// Charge each occurrence in the JSON, but count the selected resource once.
		length := len(imagePrefix(r.imageFormat)) + base64.StdEncoding.EncodedLen(len(r.raw))
		if length > (packMaxBytes-size)/len(r.imageSlots) {
			return errPackLimit
		}
		size += length * len(r.imageSlots)
		uri := imageURI(r.imageFormat, r.raw)
		for _, slot := range r.imageSlots {
			slot.holder[slot.key] = uri
		}
		result.Images++
	}
	return nil
}
