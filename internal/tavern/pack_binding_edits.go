package tavern

import (
	"crypto/rand"
	"database/sql"
	"maps"
	"reflect"
	"slices"
)

func bindingScopeJSON(scope PackScope) storyObject {
	var target any
	if scope.Kind != "global" {
		target = scope.TargetID
	}
	return storyObject{"kind": scope.Kind, "targetId": target}
}

// Match the Dart receipt identity, including an absent global target and the
// default create arguments. Map order is immaterial, edit order is not.
func bindingRequest(scope PackScope, expected PackRevision, operationID string, edits []PackEdit) string {
	items := make([]storyObject, len(edits))
	for i, edit := range edits {
		row := storyJSON(encoded(edit)).(storyObject)
		switch edit.Kind {
		case "create":
			row["enabled"] = edit.Enabled == nil || *edit.Enabled
			if edit.Aliases == nil {
				row["aliases"] = storyObject{}
			}
			// Keep the identity of receipts from before cast imports existed.
			if len(edit.CastImports) == 0 {
				delete(row, "castImports")
			}
		case "reorder":
			if len(edit.BindingIDs) == 0 {
				row["bindingIds"] = []string{}
			}
		}
		items[i] = row
	}
	raw, _ := directJSON(storyObject{
		"scope": bindingScopeJSON(scope), "expected": expected,
		"operationId": operationID, "edits": items,
	})
	return raw
}

type bindingDraft struct {
	PackBinding
	old                              PackBinding
	selected, enableRequested, reset bool
	aliasesRequested, castsRequested bool
}

func editPackScope(tx *sql.Tx, before PackSnapshot, operationID string, edits []PackEdit) (PackReceipt, error) {
	result := PackReceipt{
		OperationID: operationID, CreatedBindings: map[string]string{}, ResourceChanges: []storyObject{},
		Snapshot: PackSnapshot{Scope: before.Scope, Token: before.Token, Bindings: []PackBinding{}, Issues: []storyObject{}},
	}
	drafts := map[string]*bindingDraft{}
	order := make([]string, 0, len(before.Bindings))
	for _, b := range before.Bindings {
		draft := &bindingDraft{PackBinding: b, old: b}
		draft.SourceMap = slices.Clone(b.SourceMap)
		drafts[b.BindingID] = draft
		order = append(order, b.BindingID)
	}
	for _, edit := range edits {
		if edit.Kind != "create" && (edit.ClientKey != "" || edit.PackRef != nil) ||
			edit.Kind != "reorder" && len(edit.BindingIDs) != 0 ||
			edit.Kind != "selectVersion" && edit.PackVersion != "" ||
			edit.Kind != "setEnabled" && edit.Kind != "create" && edit.Enabled != nil ||
			edit.Kind != "create" && edit.Kind != "setAliases" && edit.Aliases != nil ||
			edit.Kind != "create" && edit.CastImports != nil ||
			edit.Kind != "setCastImports" && edit.Imports != nil ||
			(edit.Kind == "create" || edit.Kind == "reorder") && edit.BindingID != "" {
			return PackReceipt{}, errPackEdit
		}
		switch edit.Kind {
		case "create":
			if edit.PackRef == nil || edit.ClientKey == "" || result.CreatedBindings[edit.ClientKey] != "" {
				return PackReceipt{}, errPackEdit
			}
			id := rand.Text()
			result.CreatedBindings[edit.ClientKey] = id
			order = append(order, id)
			d := &bindingDraft{selected: true, aliasesRequested: true, castsRequested: true, PackBinding: PackBinding{
				BindingID: id, PackRef: *edit.PackRef, Enabled: edit.Enabled == nil || *edit.Enabled,
				OnceEpoch: 1, SourceMap: []PackSource{}, Aliases: map[string]string{}, CastImports: map[string]PackCastRef{},
			}}
			maps.Copy(d.Aliases, edit.Aliases)
			maps.Copy(d.CastImports, edit.CastImports)
			drafts[id] = d
		case "reorder":
			if len(edit.BindingIDs) != len(drafts) {
				return PackReceipt{}, errPackEdit
			}
			seen := map[string]bool{}
			for _, id := range edit.BindingIDs {
				if drafts[id] == nil || seen[id] {
					return PackReceipt{}, errPackEdit
				}
				seen[id] = true
			}
			order = slices.Clone(edit.BindingIDs)
		case "selectVersion", "setEnabled", "remove", "resetOnce", "setAliases", "setCastImports":
			d := drafts[edit.BindingID]
			if d == nil {
				return PackReceipt{}, errPackBindingMissing
			}
			switch edit.Kind {
			case "setAliases":
				if edit.Aliases == nil {
					return PackReceipt{}, errPackEdit
				}
				d.Aliases = maps.Clone(edit.Aliases)
				d.aliasesRequested = true
			case "setCastImports":
				if edit.Imports == nil {
					return PackReceipt{}, errPackEdit
				}
				d.CastImports = maps.Clone(edit.Imports)
				d.castsRequested = true
			case "selectVersion":
				d.PackRef.PackVersion = edit.PackVersion
				d.selected = true
			case "setEnabled":
				if edit.Enabled == nil {
					return PackReceipt{}, errPackEdit
				}
				d.Enabled = *edit.Enabled
				if d.Enabled {
					d.Removed = false
					d.enableRequested = true
				}
			case "remove":
				d.Enabled, d.Removed = false, true
			case "resetOnce":
				if d.reset {
					return PackReceipt{}, errPackEdit
				}
				d.reset = true
				d.OnceEpoch++
			}
		default:
			return PackReceipt{}, errPackEdit
		}
	}

	// Only the final version and epoch participate in policy adoption. Each
	// affected binding and the scope advance at most once for the whole batch.
	catalog := bindingCatalog{tx: tx, versions: map[PackRef]*bindingVersion{}}
	for i, id := range order {
		d := drafts[id]
		d.Order = i
		if err := catalog.resolve(d, &result); err != nil {
			return PackReceipt{}, err
		}
		if d.aliasesRequested {
			if err := validateBindingAliases(tx, drafts, d.Aliases); err != nil {
				return PackReceipt{}, err
			}
		}
		if err := checkBindingCasts(tx, d.PackBinding, d.castsRequested, &result.Snapshot); err != nil {
			return PackReceipt{}, err
		}
		if !reflect.DeepEqual(d.PackBinding, d.old) {
			d.BindingRevision++
			result.Changed = true
		}
		result.Snapshot.Bindings = append(result.Snapshot.Bindings, d.PackBinding)
	}
	if result.Changed {
		result.Snapshot.Token.Revision++
	}
	return result, nil
}
