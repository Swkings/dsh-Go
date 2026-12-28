package tavern

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"errors"
)

// All three components are opaque. Equal local IDs in different resource
// kinds, and a resource versus an entry in that resource, never share IDs.
type bindingSourceKey struct{ kind, resource, entry string }

func sourceKey(src PackSource) bindingSourceKey {
	return bindingSourceKey{src.Kind, src.ResourceLocalID, src.EntryLocalID}
}

type bindingPolicy struct{ timer, delay storyObject }

type bindingVersion struct {
	missing, removed bool
	keys             []bindingSourceKey
	contains         map[bindingSourceKey]bool
	books            []storyObject
	entries          []bindingSourceKey
	policies         map[bindingSourceKey]bindingPolicy
}

type bindingCatalog struct {
	tx       *sql.Tx
	versions map[PackRef]*bindingVersion
}

func (c bindingCatalog) version(ref PackRef) (*bindingVersion, error) {
	if v := c.versions[ref]; v != nil {
		return v, nil
	}
	v := &bindingVersion{contains: map[bindingSourceKey]bool{}}
	c.versions[ref] = v
	var raw []byte
	err := c.tx.QueryRow(`SELECT manifest_raw, removed FROM gameplay_pack_versions
		WHERE installed_pack_id = ? AND pack_version = ?`, ref.InstalledPackID, ref.PackVersion).Scan(&raw, &v.removed)
	if errors.Is(err, sql.ErrNoRows) {
		v.missing = true
		return v, nil
	}
	manifest, _ := storyJSON(bytes.TrimPrefix(raw, []byte("\uFEFF"))).(storyObject)
	if err != nil || manifest == nil {
		return nil, errPackStorage
	}
	for _, resource := range packRows(manifest["resources"]) {
		var key bindingSourceKey
		key.kind, _ = resource["kind"].(string)
		key.resource, _ = resource["localId"].(string)
		v.keys = append(v.keys, key)
		if key.kind == "lorebook" {
			v.books = append(v.books, resource)
		}
		for _, entry := range packRows(resource["entries"]) {
			key.entry, _ = entry["localId"].(string)
			v.keys = append(v.keys, key)
		}
	}
	for _, key := range v.keys {
		v.contains[key] = true
	}
	return v, nil
}

// Delay is a scan threshold. Only sticky/cooldown belong to the epoch policy.
// The loader distinguishes an absent declaration from explicit null.
func (c bindingCatalog) loadPolicies(ref PackRef, v *bindingVersion) error {
	if len(v.books) == 0 || v.policies != nil {
		return nil
	}
	var raw []byte
	if c.tx.QueryRow(`SELECT original_zip FROM gameplay_pack_versions
		WHERE installed_pack_id = ? AND pack_version = ?`, ref.InstalledPackID, ref.PackVersion).Scan(&raw) != nil {
		return errPackStorage
	}
	pack, err := decodePack(raw)
	if err != nil {
		return errPackStorage
	}
	v.policies = map[bindingSourceKey]bindingPolicy{}
	for _, resource := range v.books {
		id, _ := resource["localId"].(string)
		path, _ := resource["path"].(string)
		book, pointers, err := packWorldBook(pack.files[path])
		if err != nil {
			return err
		}
		mappings := map[string]string{}
		for _, entry := range packRows(resource["entries"]) {
			pointer, _ := entry["pointer"].(string)
			mappings[pointer], _ = entry["localId"].(string)
		}
		for i, entry := range book.Entries {
			key := bindingSourceKey{"lorebook", id, mappings[pointers[i]]}
			if key.entry == "" {
				return errPackStorage
			}
			policy := bindingPolicy{storyObject{}, storyObject{}}
			for _, field := range []string{"sticky", "cooldown"} {
				if value := entry.raw.values[field]; value != nil {
					policy.timer[field] = storyJSON(value)
				}
			}
			if value := entry.raw.values["delay"]; value != nil {
				policy.delay["delay"] = storyJSON(value)
			}
			v.entries = append(v.entries, key)
			v.policies[key] = policy
		}
	}
	return nil
}

func (c bindingCatalog) resolve(d *bindingDraft, result *PackReceipt) error {
	current, err := c.version(d.PackRef)
	if err != nil {
		return err
	}
	requireAvailable := d.selected || d.enableRequested && d.Enabled && !d.Removed
	if current.missing || current.removed {
		if requireAvailable {
			if current.missing {
				return errPackMissing
			}
			return errPackUnavailable
		}
		result.Snapshot.Issues = append(result.Snapshot.Issues, bindingVersionIssue(d.PackBinding, current.missing))
	}
	index := map[bindingSourceKey]int{}
	for i, src := range d.SourceMap {
		index[sourceKey(src)] = i
	}
	for _, key := range current.keys {
		if _, known := index[key]; !known {
			index[key] = len(d.SourceMap)
			d.SourceMap = append(d.SourceMap, PackSource{
				Kind: key.kind, ResourceLocalID: key.resource, EntryLocalID: key.entry, StableID: rand.Text(),
			})
		}
	}
	if requireAvailable || d.reset {
		if err := c.loadPolicies(d.PackRef, current); err != nil {
			return err
		}
		for _, key := range current.entries {
			source := &d.SourceMap[index[key]]
			next := current.policies[key].timer
			if source.WIPolicyEpoch != d.OnceEpoch {
				source.WIPolicyEpoch, source.WIPolicy = d.OnceEpoch, storyCopy(next).(storyObject)
			} else if !stateEqual(source.WIPolicy, next) {
				return errPackTimerPolicy
			}
		}
	}

	change := func(src PackSource, kind string) storyObject {
		row := storyObject{
			"bindingId": d.BindingID, "kind": src.Kind, "resourceLocalId": src.ResourceLocalID,
			"stableId": src.StableID, "change": kind, "beforeEpoch": nil, "afterEpoch": d.OnceEpoch,
		}
		if d.old.OnceEpoch != 0 {
			row["beforeEpoch"] = d.old.OnceEpoch
		}
		if src.EntryLocalID != "" {
			row["entryLocalId"] = src.EntryLocalID
		}
		result.ResourceChanges = append(result.ResourceChanges, row)
		return row
	}
	if d.old.PackRef != d.PackRef {
		previous := &bindingVersion{}
		if d.old.BindingID != "" {
			previous, err = c.version(d.old.PackRef)
			if err != nil {
				return err
			}
		}
		for _, key := range current.keys {
			if !previous.contains[key] {
				i := index[key]
				change(d.SourceMap[i], "added")["newIdentity"] = i >= len(d.old.SourceMap)
			}
		}
		for _, key := range previous.keys {
			if !current.contains[key] {
				i, ok := index[key]
				if !ok {
					return errPackStorage
				}
				change(d.SourceMap[i], "removed")
			}
		}
		if len(current.entries) > 0 {
			if err := c.loadPolicies(d.old.PackRef, previous); err != nil {
				return err
			}
			for _, key := range current.entries {
				prior, ok := previous.policies[key]
				next := current.policies[key]
				if ok && !stateEqual(prior.delay, next.delay) {
					diff := change(d.SourceMap[index[key]], "delay_changed")
					diff["before"], diff["after"] = prior.delay, next.delay
				}
			}
		}
	}
	if d.reset {
		// Even an entry absent from this version gets a new consumption identity.
		for _, src := range d.old.SourceMap {
			change(src, "identity_changed")
		}
	}
	return nil
}
