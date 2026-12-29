package tavern

import (
	"fmt"
	"strconv"
)

type cardExportResource struct {
	PackCardOffer
	binding, local, path string
	imageFormat          string
	imageSlots           []cardImageSlot
	raw                  []byte
	ids                  map[string]string
	book                 worldBook
	pointers             []string
	rules                []storyObject
}

func exportResource(row composedPack, r storyObject, raw []byte, inspection storyObject) (cardExportResource, error) {
	item := cardExportResource{binding: row.bindingID, local: r["localId"].(string), path: r["path"].(string), raw: raw, ids: map[string]string{}}
	item.ID = legacyID("pack-card", string(encoded([]string{item.binding, item.local})))
	item.Kind = r["kind"].(string)
	item.Scope = row.scope.Kind
	for _, e := range packRows(r["entries"]) {
		item.ids[e["pointer"].(string)] = e["localId"].(string)
	}
	switch item.Kind {
	case "lorebook":
		book, ptrs, err := packWorldBook(raw)
		if err != nil {
			return item, errPackCardUnsupported
		}
		item.book, item.pointers = book, ptrs
		item.Entries = len(ptrs)
	case "regex":
		doc := storyJSON(packResourceJSON(raw, "regex"))
		rows, list := doc.([]any)
		if !list {
			rows = []any{doc}
		}
		var checks []storyObject
		for _, saved := range packRows(inspection["resources"]) {
			if saved["localId"] == item.local {
				checks = packRows(saved["regexDiagnostics"])
				break
			}
		}
		if len(checks) != len(rows) {
			return item, errPackCardUnsupported
		}
		for i, value := range rows {
			rule, ok := value.(storyObject)
			if !ok {
				continue
			}
			ptr := ""
			if list {
				ptr = "/" + strconv.Itoa(i)
			} else if item.ids[""] == "" {
				item.ids[""] = item.local
			}
			// Diagnostics refer to the original indices, including invalid
			// placeholders which do not become exported rules.
			if checks[i]["status"] == "incompatible" || checks[i]["status"] == "skipped" || storyTruthy(rule["disabled"]) {
				rule["disabled"] = true
			}
			item.rules = append(item.rules, rule)
			item.pointers = append(item.pointers, ptr)
		}
		item.Entries = len(item.rules)
	}
	for _, ptr := range item.pointers {
		if item.ids[ptr] == "" {
			return item, errPackCardUnsupported
		}
	}
	return item, nil
}

func (p *cardExportPlan) reserveIDs() {
	reserve := func(v any) {
		if id, ok := v.(string); ok {
			p.reserved[id] = true
		}
	}
	for _, rule := range packRows(p.ext["regex_scripts"]) {
		reserve(rule["id"])
	}
	book, _ := p.data["character_book"].(storyObject)
	switch rows := book["entries"].(type) {
	case []any:
		for _, entry := range packRows(rows) {
			reserve(entry["id"])
		}
	case storyObject:
		for key, v := range rows {
			reserve(key)
			entry, _ := v.(storyObject)
			reserve(entry["uid"])
		}
	}
	for _, path := range [][]string{{"state", "rules"}, {"director", "eventRules", "rules"}, {"components", "custom"}} {
		value, _ := stateLookup(p.own, path)
		for _, row := range packRows(value) {
			reserve(row["id"])
			if path[0] == "director" {
				reserve(row["name"])
			}
			for _, action := range packRows(row["do"]) {
				if action["type"] == "event" {
					reserve(action["name"])
				}
			}
		}
	}
	skills, _ := stateLookup(p.own, []string{"dice", "skills"})
	m, _ := skills.(storyObject)
	for id := range m {
		reserve(id)
	}
}

func (p *cardExportPlan) exportID(kind string, r cardExportResource, index int) string {
	return p.localName(kind, r.binding, r.local, r.ids[r.pointers[index]])
}

type cardExportIdentity struct{ kind, binding, resource, local string }

// Cross-source event references can precede their handler. Repeated names
// must get one destination. Non-resource identities hash a JSON null.
func (p *cardExportPlan) localName(kind, binding, resource, local string) string {
	if binding == "" {
		return local
	}
	key := cardExportIdentity{kind, binding, resource, local}
	if id := p.identities[key]; id != "" {
		return id
	}
	var resourceID any
	if resource != "" {
		resourceID = resource
	}
	sum := legacyConfigDigest(storyObject{"kind": kind, "bindingId": binding, "resourceLocalId": resourceID, "localId": local})
	base := fmt.Sprintf("dshgo_export_%s_%x", kind, sum[:10])
	id := base
	for suffix := 1; p.reserved[id]; suffix++ {
		id = base + "-" + strconv.Itoa(suffix)
	}
	p.reserved[id] = true
	if p.identities == nil {
		p.identities = map[cardExportIdentity]string{}
	}
	p.identities[key] = id
	return id
}

func (p *cardExportPlan) mergeResources(chosen []cardExportResource, result *PackCardPreview) error {
	if err := p.embedImages(chosen, result); err != nil {
		return err
	}
	var before, after []any
	for _, r := range chosen {
		if r.Kind == "cast" {
			result.Cast = r.Entries
		}
		if r.Kind != "regex" {
			continue
		}
		for i, rule := range r.rules {
			if err := cardExportIssue(rule); err != nil {
				return err
			}
			rule["id"] = p.exportID("regex", r, i)
			if r.Scope == "global" {
				before = append(before, rule)
			} else {
				after = append(after, rule)
			}
		}
		result.Regexes += r.Entries
	}
	if result.Regexes > 0 {
		scripts, exists := p.ext["regex_scripts"]
		old, ok := scripts.([]any)
		if exists && !ok {
			return errPackCardUnsupported
		}
		p.ext["regex_scripts"] = append(append(before, old...), after...)
		p.data["extensions"] = p.ext
	}
	return p.mergeBooks(chosen, result)
}
