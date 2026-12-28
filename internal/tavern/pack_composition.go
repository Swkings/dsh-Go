package tavern

import (
	"database/sql"
	"errors"
	"maps"
	"slices"
)

// These flags cover reference resolution, not approval to execute a registry.
// The host card and the durable cast receipts stay on the library side.
type packComposition struct {
	rows                                             []composedPack
	state                                            packStateComposition
	events                                           packEventComposition
	protected                                        bool
	stateReferencesEligible, eventReferencesEligible bool
}

type composedPack struct {
	scope                                  PackScope
	bindingID, name                        string
	definition, regex, worldInfo, eligible bool
	references                             []packReference
	cast                                   map[string]PackCast
	issues                                 []string
}

func (r *composedPack) issue(code string) {
	if code != "" && !slices.Contains(r.issues, code) {
		r.issues = append(r.issues, code)
	}
}

func compositionVersion(tx *sql.Tx, ref PackRef) (PackVersion, error) {
	const query = packVersionSQL + " AND p.installed_pack_id = ? AND v.pack_version = ? AND v.removed = 0"
	v, err := scanPackVersion(tx.QueryRow(query, ref.InstalledPackID, ref.PackVersion))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return PackVersion{}, errPackStorage
	}
	return v, nil
}

// A proposed scope replaces a whole saved scope before this call. References
// may look forward in the resulting snapshot, never outside that snapshot.
func composePacks(tx *sql.Tx, host, actor string, card storyObject, scopes []PackSnapshot, roster []string) (packComposition, error) {
	c := packComposition{stateReferencesEligible: true, eventReferencesEligible: true}
	ordered, err := compositionScopes(host, actor, scopes, roster)
	if err != nil {
		return packComposition{}, err
	}
	byID := map[string]packDeclaration{}
	var definitions []packDefinitionSource
	var definitionScopes directorPacks
	stateEligible := true
	versions := map[PackRef]PackVersion{}
	for _, snapshot := range ordered {
		scope, fact := snapshot.Scope, snapshot.fact()
		shared := scope.Kind != "character"
		definition := shared || scope.TargetID == host
		if definition && len(snapshot.Bindings) != 0 {
			definitionScopes = append(definitionScopes, snapshot)
		}
		for _, b := range snapshot.Bindings {
			if !fact.active(b) {
				if definition && b.Enabled && !b.Removed {
					stateEligible = false
				}
				continue
			}
			ref := b.PackRef
			v, known := versions[ref]
			if !known {
				v, err = compositionVersion(tx, ref)
				if err != nil {
					return packComposition{}, err
				}
				v.describe()
				versions[ref] = v
			}
			if v.Manifest == nil {
				if definition {
					stateEligible = false
				}
				continue
			}
			r := composedPack{
				scope: scope, bindingID: b.BindingID, name: v.Name,
				definition: definition,
				regex:      shared || scope.TargetID == actor,
				worldInfo:  shared || roster == nil || slices.Contains(roster, scope.TargetID),
				cast:       map[string]PackCast{},
			}
			source := newPackDeclaration(v.Manifest, r.definition)
			source.aliases = b.Aliases
			byID[b.BindingID] = source
			r.eligible = source.problem == ""
			if r.definition {
				r.issue(source.problem)
				if r.eligible {
					definitions = append(definitions, packDefinitionSource{b.BindingID, v.Manifest})
				} else {
					stateEligible = false
				}
				if _, ok := source.raw["tools"]; ok && r.eligible {
					r.issue("not_composed")
				}
			}
			for _, id := range slices.Sorted(maps.Keys(b.CastImports)) {
				cast, published, err := lookupBindingCast(tx, b.CastImports[id])
				if err != nil {
					return packComposition{}, err
				}
				code := bindingCastIssue(b, id, cast, published)
				r.issue(code)
				if code == "" || code == "cast_source_version_mismatch" {
					r.cast[id] = *cast
				}
			}
			c.rows = append(c.rows, r)
		}
	}
	legacy := newPackDeclaration(storyObject{"dshgo": card}, true)
	c.state = composePackState(card, definitions)
	c.events = composePackEvents(card, definitionScopes, definitions)
	c.state.eligible = c.state.eligible && stateEligible
	director, _ := card["director"].(storyObject)
	c.protected = director["secretSlots"] != nil || slices.ContainsFunc(definitions, packDefinitionSource.protected)
	for i := range c.rows {
		r := &c.rows[i]
		if r.definition && r.eligible {
			c.resolveReferences(r, legacy, byID)
		}
	}
	return c, nil
}

func compositionScopes(host, actor string, scopes []PackSnapshot, roster []string) ([]PackSnapshot, error) {
	if host == "" || actor != host && !slices.Contains(roster, actor) {
		return nil, errPackScope
	}
	seen := map[string]bool{}
	byScope := map[PackScope]PackSnapshot{}
	var chat PackScope
	for _, s := range scopes {
		if _, duplicate := byScope[s.Scope]; duplicate {
			return nil, errPackScope
		}
		if s.Scope.Kind == "chat" {
			if chat.Kind != "" || s.Scope.TargetID == "" {
				return nil, errPackScope
			}
			chat = s.Scope
		}
		for _, b := range s.Bindings {
			if b.BindingID == "" || seen[b.BindingID] {
				return nil, errPackScope
			}
			seen[b.BindingID] = true
		}
		byScope[s.Scope] = s
	}
	var ordered []PackSnapshot
	add := func(key PackScope) {
		if s, ok := byScope[key]; ok {
			ordered = append(ordered, s)
			delete(byScope, key)
		}
	}
	add(PackScope{Kind: "global"})
	for _, id := range roster {
		add(PackScope{"character", id})
	}
	add(PackScope{"character", host})
	if chat.Kind != "" {
		add(chat)
	}
	if len(byScope) != 0 {
		return nil, errPackScope
	}
	return ordered, nil
}
