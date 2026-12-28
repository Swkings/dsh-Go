package tavern

type packDefinitionSource struct {
	bindingID string
	manifest  storyObject
}

func (source packDefinitionSource) protected() bool {
	ext, _ := source.manifest["dshgo"].(storyObject)
	director, _ := ext["director"].(storyObject)
	return director["secretSlots"] != nil
}

// Only the host's declarations participate, even when another member speaks.
// The caller holds Library.mu while capturing the scopes and versions.
func (l *Library) packDefinitions(path string) (directorPacks, []packDefinitionSource, error) {
	packs, err := l.directorPacks(path)
	if err != nil || len(packs) == 0 {
		return packs, nil, err
	}
	store, err := l.packCatalog(false)
	if err != nil {
		return nil, nil, err
	}
	defer store.db.Close()
	var sources []packDefinitionSource
	versions := map[PackRef]storyObject{}
	for _, scope := range packs {
		fact := scope.fact()
		for _, b := range scope.Bindings {
			if !fact.active(b) {
				continue
			}
			manifest, loaded := versions[b.PackRef]
			if !loaded {
				v, err := store.boundVersion(b.PackRef)
				if err != nil {
					return nil, nil, err
				}
				if v == nil || v.Removed {
					return nil, nil, errPackRevision
				}
				manifest = v.Manifest
				versions[b.PackRef] = manifest
			}
			raw, present := manifest["dshgo"]
			decl, ok := raw.(storyObject)
			version, explicit := decl["v"]
			if present && !ok || explicit && !storyVersionOne(version) {
				continue
			}
			sources = append(sources, packDefinitionSource{b.BindingID, manifest})
		}
	}
	return packs, sources, nil
}
