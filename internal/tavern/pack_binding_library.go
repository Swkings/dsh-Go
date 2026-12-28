package tavern

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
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
	return store.bindingView(snapshot)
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
	result, err := store.updateScope(scope, expected, rand.Text(), edits, true)
	if err != nil {
		return PackScopeView{}, err
	}
	return store.bindingView(result.Snapshot)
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
	for _, b := range snapshot.Bindings {
		row := BoundPack{BindingID: b.BindingID, PackRef: b.PackRef, Enabled: b.Enabled,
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
		view.Bindings = append(view.Bindings, row)
	}
	return view, nil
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
