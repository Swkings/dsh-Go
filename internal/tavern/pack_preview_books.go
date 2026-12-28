package tavern

import (
	"database/sql"
	"slices"
)

func (l *Library) previewPackBooks(tx *sql.Tx, host string, t tree, group *groupRoster, snapshots []PackSnapshot) (bool, error) {
	catalog := bindingCatalog{tx: tx, versions: map[PackRef]*bindingVersion{}}
	books := map[PackScope][]worldBook{}
	var chat string
	for _, snapshot := range snapshots {
		scope, fact := snapshot.Scope, snapshot.fact()
		if scope.Kind == "chat" {
			chat = scope.TargetID
		}
		for _, b := range snapshot.Bindings {
			if !fact.active(b) {
				continue
			}
			v, err := catalog.version(b.PackRef)
			if err != nil {
				return false, err
			}
			// SourceMap also retains identities of resources absent from
			// the proposed version. Only the manifest selects active books.
			for _, src := range b.SourceMap {
				if src.Kind == "lorebook" && src.EntryLocalID == "" && v.contains[sourceKey(src)] {
					books[scope] = append(books[scope], worldBook{id: src.StableID})
				}
			}
		}
	}
	// A group reply and a director plan never load the union of a
	// non-speaking host's books and the roster's books.
	if group != nil {
		if conflict, err := l.previewBookSet(host, t, packScopes(host, chat, group), books); conflict || err != nil {
			return conflict, err
		}
	}
	return l.previewBookSet(host, t, packScopes(host, chat, nil), books)
}

func (l *Library) previewBookSet(host string, t tree, scopes []PackScope, books map[PackScope][]worldBook) (bool, error) {
	var bound []worldBook
	ids := map[string]bool{}
	for _, scope := range scopes {
		for _, book := range books[scope] {
			bound = append(bound, book)
			ids[book.id] = true
		}
	}
	if len(bound) == 0 {
		return false, nil
	}
	// Don't make disabling a binding depend on an unrelated damaged book.
	selected := activeBooks(t)
	var linked []string
	for _, id := range selected {
		if id != embeddedBook && ids[id] {
			linked = append(linked, id)
		}
	}
	_, legacy, err := l.loadBooks(host, tree{{Books: &linked}}, false)
	if err != nil {
		return false, errBook
	}
	if slices.Contains(selected, embeddedBook) {
		for _, scope := range scopes {
			if scope.Kind != "character" || !ids[scope.TargetID+":card"] {
				continue
			}
			_, embedded, err := l.loadBooks(scope.TargetID, tree{{}}, false)
			if err != nil {
				return false, errBook
			}
			legacy = append(legacy, embedded...)
		}
	}
	_, err = mergePackBooks(legacy, bound)
	if err == errPackBookIdentity {
		return true, nil
	}
	return false, err
}
