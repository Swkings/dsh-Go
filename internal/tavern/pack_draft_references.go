package tavern

import "strconv"

func addDraftMedia(manifest storyObject, files map[string][]byte, media []draftAsset) {
	resources := manifest["resources"].([]any)
	ids := map[string]string{}
	for i, item := range media {
		n := strconv.Itoa(i + 1)
		path := "assets/" + n + "." + item.Format
		id := "asset-" + n
		ids[item.path] = id
		files[path] = item.data
		resources = append(resources, storyObject{"localId": id, "kind": "asset", "path": path})
	}
	manifest["resources"] = resources
	// Draft exports preserve dshgo verbatim. Only recognized image slots
	// get explicit self references. Never substitute URIs in arbitrary text.
	decl, _ := manifest["dshgo"].(storyObject)
	refs := manifest["references"].([]any)
	link := func(path ...string) {
		if packReferencePosition(decl, path) != "asset" {
			return
		}
		value, _ := stateLookup(decl, path)
		uri, _ := value.(string)
		if id := ids[embeddedDraftPath(uri)]; id != "" {
			refs = append(refs, storyObject{"kind": "asset", "source": "self", "pointer": statePointer(path), "localId": id})
		}
	}
	link("theme", "background")
	cast, _ := decl["cast"].([]any)
	for i, member := range cast {
		index := strconv.Itoa(i)
		link("cast", index, "sprites")
		list, _ := stateLookup(member, []string{"card", "assets"})
		assets, _ := list.([]any)
		for j := range assets {
			link("cast", index, "card", "assets", strconv.Itoa(j), "uri")
		}
	}
	manifest["references"] = refs
}
