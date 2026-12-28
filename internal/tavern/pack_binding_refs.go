package tavern

import (
	"database/sql"
	"errors"
	"maps"
	"slices"
)

var (
	errPackCastInvalid  = errors.New("tavern/pack-cast-invalid")
	errPackCastMissing  = errors.New("tavern/pack-cast-missing")
	errPackCastPending  = errors.New("tavern/pack-cast-pending")
	errPackCastMismatch = errors.New("tavern/pack-cast-mismatch")
)

func validateBindingAliases(tx *sql.Tx, drafts map[string]*bindingDraft, aliases map[string]string) error {
	for _, name := range slices.Sorted(maps.Keys(aliases)) {
		id := aliases[name]
		if name == "" || name == "self" || name == "card" || id == "" {
			return errPackEdit
		}
		if drafts[id] != nil {
			continue
		}
		// Targets may be in other scopes, including disabled bindings. Scope
		// tables are materialized only on the first successful write.
		var exists bool
		if tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='gameplay_bindings')").Scan(&exists) != nil {
			return errPackStorage
		}
		if exists && tx.QueryRow("SELECT EXISTS(SELECT 1 FROM gameplay_bindings WHERE binding_id=?)", id).Scan(&exists) != nil {
			return errPackStorage
		}
		if !exists {
			return errPackBindingMissing
		}
	}
	return nil
}

// Both explicit import paths publish the same kind of character receipt.
// Choosing a newer version never adopts a replacement character.
func bindingCastIssue(b PackBinding, localID string, cast *PackCast, published bool) string {
	ref := b.CastImports[localID]
	switch {
	case localID == "" || ref.DomainID == "" || ref.OperationID == "":
		return "invalid_cast_import"
	case cast == nil:
		return "cast_import_not_found"
	case !published:
		return "cast_import_not_adopted"
	case cast.Ref.InstalledPackID != b.PackRef.InstalledPackID || cast.Ref.PackVersion == "" ||
		cast.LocalCastID != localID || !idPattern.MatchString(cast.CharacterID):
		return "cast_import_mismatch"
	case cast.Ref.PackVersion != b.PackRef.PackVersion:
		return "cast_source_version_mismatch"
	}
	return ""
}

// Historical references remain inspectable and removable. Only an explicit
// assignment requires every entry in the final map to be confirmed locally.
func checkBindingCasts(tx *sql.Tx, b PackBinding, requested bool, snapshot *PackSnapshot) error {
	for _, id := range slices.Sorted(maps.Keys(b.CastImports)) {
		ref := b.CastImports[id]
		cast, published, err := lookupBindingCast(tx, ref)
		if err != nil {
			return err
		}
		code := bindingCastIssue(b, id, cast, published)
		if code == "" {
			continue
		}
		if requested {
			switch code {
			case "invalid_cast_import":
				return errPackCastInvalid
			case "cast_import_not_found":
				return errPackCastMissing
			case "cast_import_not_adopted":
				return errPackCastPending
			case "cast_import_mismatch":
				return errPackCastMismatch
			}
		}
		issue := storyObject{"code": code, "bindingId": b.BindingID, "localCastId": id,
			"castImport": storyObject{"domainId": ref.DomainID, "operationId": ref.OperationID}}
		switch code {
		case "cast_import_not_adopted":
			issue["state"] = "prepared"
		case "cast_source_version_mismatch":
			issue["sourcePackRef"] = storyObject{"installedPackId": cast.Ref.InstalledPackID, "packVersion": cast.Ref.PackVersion}
			issue["selectedPackRef"] = storyObject{"installedPackId": b.PackRef.InstalledPackID, "packVersion": b.PackRef.PackVersion}
			issue["characterId"] = cast.CharacterID
		}
		snapshot.Issues = append(snapshot.Issues, issue)
	}
	return nil
}
