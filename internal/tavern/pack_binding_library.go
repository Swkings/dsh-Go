package tavern

import (
	"database/sql"
	"errors"
	"os"
	"strings"
)

func (l *Library) packScope(t PackTarget) (PackScope, error) {
	switch t.Kind {
	case "global":
		if t.CardID == "" && t.ChatID == "" {
			return PackScope{Kind: t.Kind}, nil
		}
	case "character", "chat":
		if !idPattern.MatchString(t.CardID) {
			break
		}
		if _, err := l.card(t.CardID); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return PackScope{}, errPackScope
			}
			return PackScope{}, errPackStorage
		}
		if t.Kind == "character" && t.ChatID == "" {
			return PackScope{Kind: t.Kind, TargetID: t.CardID}, nil
		}
		if t.Kind == "chat" && idPattern.MatchString(t.ChatID) {
			path, err := l.path(t.CardID, t.ChatID)
			if err != nil {
				return PackScope{}, errPackStorage
			}
			if _, err = readTree(path); err == nil {
				return PackScope{Kind: t.Kind, TargetID: t.ChatID}, nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				return PackScope{}, errPackStorage
			}
		}
	}
	return PackScope{}, errPackScope
}

func (l *Library) Bindings(target PackTarget) (PackScopeView, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	scope, err := l.packScope(target)
	if err != nil {
		return PackScopeView{}, err
	}
	store, err := l.packCatalog(false)
	if errors.Is(err, errPackMissing) {
		return PackScopeView{Bindings: []BoundPack{}}, nil
	}
	if err != nil {
		return PackScopeView{}, err
	}
	defer store.db.Close()
	snapshot, err := store.scope(scope)
	if err != nil {
		return PackScopeView{}, err
	}
	view, err := store.bindingView(snapshot)
	if err != nil {
		return PackScopeView{}, err
	}
	view.Targets, err = store.aliasTargets()
	return view, err
}

func (l *Library) PreviewBindings(target PackTarget, expected PackRevision, edits []PackEdit) (PackScopeView, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	scope, err := l.packScope(target)
	if err != nil {
		return PackScopeView{}, err
	}
	store, err := l.packCatalog(false)
	if err != nil {
		return PackScopeView{}, err
	}
	defer store.db.Close()
	snapshot, composition, err := l.previewPackScope(store, target, scope, expected, edits)
	if err != nil {
		return PackScopeView{}, err
	}
	view, err := store.bindingView(snapshot)
	if err != nil {
		return PackScopeView{}, err
	}
	view.Composition = composition
	return view, nil
}

func (l *Library) SetBindings(target PackTarget, expected PackRevision, operationID string, edits []PackEdit) (PackChange, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	scope, err := l.packScope(target)
	if err != nil {
		return PackChange{}, err
	}
	store, err := l.packCatalog(false)
	if err != nil {
		return PackChange{}, err
	}
	defer store.db.Close()
	result, err := store.updateScope(scope, expected, operationID, edits, false)
	if err != nil {
		return PackChange{}, err
	}
	return PackChange{OperationID: result.OperationID, Changed: result.Changed}, nil
}

func (s packStore) bindingView(snapshot PackSnapshot) (PackScopeView, error) {
	view := PackScopeView{Token: snapshot.Token, Bindings: []BoundPack{}}
	castIssues := map[string][]string{}
	for _, issue := range snapshot.Issues {
		id, _ := issue["bindingId"].(string)
		code, _ := issue["code"].(string)
		if code != "version_not_found" && code != "version_unavailable" {
			castIssues[id] = packCodes(castIssues[id], []any{issue})
		}
	}
	for _, b := range snapshot.Bindings {
		row := BoundPack{BindingID: b.BindingID, PackRef: b.PackRef, Enabled: b.Enabled,
			Aliases: b.Aliases, CastImports: b.CastImports,
			Removed: b.Removed, OnceEpoch: b.OnceEpoch, Issues: []string{}}
		v, err := s.boundVersion(b.PackRef)
		if err != nil {
			return PackScopeView{}, err
		}
		if v == nil {
			row.Unavailable = true
			row.Issues = append(row.Issues, "version_not_found")
		} else {
			v.describe()
			row.Name, row.Unavailable = v.Name, v.Removed
			switch {
			case v.Removed:
				row.Issues = append(row.Issues, "version_unavailable")
			case b.Enabled && !b.Removed:
				res, err := s.resources(snapshot.Scope, b, v, true, true)
				if err != nil {
					return PackScopeView{}, err
				}
				row.Books = len(res.books)
				// Keep the editor reachable so a damaged rule set can be disabled.
				if err := res.resolveRegex(); err != nil {
					row.Issues = append(row.Issues, "invalid-regex-resource")
				} else {
					row.Regexes = len(res.regex)
					row.Issues = append(row.Issues, res.issues...)
				}
			}
		}
		row.Issues = append(row.Issues, castIssues[b.BindingID]...)
		view.Bindings = append(view.Bindings, row)
	}
	return view, nil
}

func (s packStore) aliasTargets() ([]PackAliasTarget, error) {
	// Older catalogs acquire the binding tables on their first write.
	var installed bool
	if s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='gameplay_bindings')").Scan(&installed) != nil {
		return nil, errPackStorage
	}
	if !installed {
		return nil, nil
	}
	rows, err := s.db.Query(`SELECT b.binding_id, b.scope, b.target, p.external_pack_id,
		CASE WHEN json_type(ltrim(v.manifest_raw, char(65279)), '$.name')='text'
			THEN json_extract(ltrim(v.manifest_raw, char(65279)), '$.name') END
		FROM gameplay_bindings b JOIN gameplay_pack_versions v USING(installed_pack_id,pack_version)
		JOIN gameplay_packs p USING(installed_pack_id)
		WHERE b.removed=0 AND v.removed=0 ORDER BY b.scope, b.target, b.sort_order, b.rowid`)
	if err != nil {
		return nil, errPackStorage
	}
	defer rows.Close()
	var targets []PackAliasTarget
	for rows.Next() {
		var t PackAliasTarget
		var name sql.NullString
		if rows.Scan(&t.BindingID, &t.Scope.Kind, &t.Scope.TargetID, &t.Name, &name) != nil {
			return nil, errPackStorage
		}
		if strings.TrimSpace(name.String) != "" {
			t.Name = name.String
		}
		targets = append(targets, t)
	}
	if rows.Err() != nil {
		return nil, errPackStorage
	}
	return targets, nil
}

func (s packStore) boundVersion(ref PackRef) (*PackVersion, error) {
	const query = packVersionSQL + " AND p.installed_pack_id = ? AND v.pack_version = ?"
	v, err := scanPackVersion(s.db.QueryRow(query, ref.InstalledPackID, ref.PackVersion))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errPackStorage
	}
	return &v, nil
}

func (s packStore) resources(scope PackScope, b PackBinding, v *PackVersion, books, regex bool) (packResources, error) {
	raw, err := s.archive(b.PackRef)
	if err != nil {
		return packResources{}, err
	}
	pack, err := decodePack(raw)
	if err != nil || pack.digest != v.Digest {
		return packResources{}, errPackStorage
	}
	return resolvePackResources(scope, b, pack, v.Inspection, books, regex)
}
