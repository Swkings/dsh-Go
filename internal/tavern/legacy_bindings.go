package tavern

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"unicode/utf8"

	"github.com/ncruces/go-sqlite3"
)

func (m *migration) stageBindings(ctx context.Context, source *sql.DB, tx *sql.Tx) error {
	// The source has one connection. Use it for both the ordered scope cursor
	// and the nested binding/source reads without reopening the database.
	old, err := source.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	defer old.Rollback()
	if err := m.mapLegacyPacks(ctx, old, tx); err != nil {
		return cmp.Or(ctx.Err(), err)
	}
	var objects, tables, policy int
	err = old.QueryRowContext(ctx, `SELECT COUNT(*), COUNT(*) FILTER (WHERE type='table'),
		(SELECT COUNT(*) FROM pragma_table_info('gameplay_source_ids') WHERE name IN ('wi_policy_epoch','wi_policy_json'))
		FROM pragma_table_list WHERE schema='main' AND name IN ('gameplay_scopes','gameplay_bindings','gameplay_source_ids')`).
		Scan(&objects, &tables, &policy)
	if err != nil || objects != tables || tables != 0 && tables != 3 || policy == 1 {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	if tables == 0 {
		return nil
	}
	columns := "NULL,NULL" // Schema 14 predates timer declarations.
	if policy == 2 {
		columns = "wi_policy_epoch,wi_policy_json"
	} else if m.preview.Version >= 15 {
		return errDatabase
	}
	scopes, err := old.QueryContext(ctx, `SELECT b.scope, b.target, g.revision, COUNT(*),
		EXISTS(SELECT 1 FROM chats c WHERE c.id=b.target)
		FROM gameplay_bindings b LEFT JOIN gameplay_scopes g ON b.scope=g.scope AND b.target=g.target
		GROUP BY b.scope,b.target ORDER BY g.rowid`)
	if err != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	defer scopes.Close()
	catalog := bindingCatalog{tx: tx, versions: map[PackRef]*bindingVersion{}}
	ready := false
	for scopes.Next() {
		var scope PackScope
		var revision, count int
		var hasChat bool
		if scopes.Scan(&scope.Kind, &scope.TargetID, &revision, &count, &hasChat) != nil || revision < 1 {
			return cmp.Or(ctx.Err(), errDatabase)
		}
		target := scope.TargetID
		switch scope.Kind {
		case "global":
			if target != "" {
				return errDatabase
			}
		case "character":
			if _, ok := m.cards[target]; !ok {
				m.preview.SkippedBindings += count
				continue
			}
			target = legacyID("card", target)
		case "chat":
			if !hasChat {
				m.preview.SkippedBindings += count
				continue
			}
			target = legacyID("chat", target)
		default:
			return errDatabase
		}
		if !ready {
			if _, err := tx.ExecContext(ctx, packBindingSchema); err != nil {
				return cmp.Or(ctx.Err(), errPackStorage)
			}
			ready = true
		}
		// Never upsert a binding or reassign a stable ID. A late collision
		// invalidates every earlier row in the same scope, including aliases.
		if _, err := tx.ExecContext(ctx, "SAVEPOINT legacy_scope"); err != nil {
			return cmp.Or(ctx.Err(), errPackStorage)
		}
		migrated, enabled, err := m.copyBindingScope(ctx, old, catalog, scope, target, revision, columns)
		switch err {
		case errPackConflict:
			if _, err := tx.ExecContext(ctx, "ROLLBACK TO legacy_scope"); err != nil {
				return cmp.Or(ctx.Err(), errPackStorage)
			}
			m.preview.SkippedBindings += count
		case nil:
			m.preview.Bindings += count
			m.preview.EnabledBindings += enabled
			maps.Copy(m.migratedBindings, migrated)
		default:
			return cmp.Or(ctx.Err(), err)
		}
		if _, err := tx.ExecContext(ctx, "RELEASE legacy_scope"); err != nil {
			return cmp.Or(ctx.Err(), errPackStorage)
		}
	}
	if scopes.Err() != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	return m.copyBindingAliases(ctx, old, tx)
}

func (m *migration) mapLegacyPacks(ctx context.Context, old, tx *sql.Tx) error {
	rows, err := old.QueryContext(ctx, `SELECT installed_pack_id, external_pack_id FROM gameplay_packs p
		WHERE EXISTS(SELECT 1 FROM gameplay_pack_versions v WHERE v.installed_pack_id=p.installed_pack_id)`)
	if err != nil {
		return errDatabase
	}
	defer rows.Close()
	for rows.Next() {
		var installed, external, local string
		if rows.Scan(&installed, &external) != nil {
			return errDatabase
		}
		if tx.QueryRowContext(ctx, "SELECT installed_pack_id FROM gameplay_packs WHERE external_pack_id=?", external).Scan(&local) != nil {
			return errPackStorage
		}
		m.packIDs[installed] = local
	}
	if rows.Err() != nil {
		return errDatabase
	}
	return nil
}

func (m *migration) copyBindingScope(ctx context.Context, old *sql.Tx, catalog bindingCatalog, scope PackScope, target string, revision int, columns string) (map[string]string, int, error) {
	if _, err := catalog.tx.ExecContext(ctx, "INSERT INTO gameplay_scopes(scope,target,revision) VALUES(?,?,?)",
		scope.Kind, target, revision); err != nil {
		return nil, 0, legacyBindingWriteError(err)
	}
	rows, err := old.QueryContext(ctx, `SELECT b.binding_id,b.revision,v.installed_pack_id,v.pack_version,
		b.enabled,b.removed,b.sort_order,b.once_epoch
		FROM gameplay_bindings b LEFT JOIN gameplay_pack_versions v
		ON v.installed_pack_id=b.installed_pack_id AND v.pack_version=b.pack_version
		WHERE b.scope=? AND b.target=? ORDER BY b.sort_order,b.rowid`, scope.Kind, scope.TargetID)
	if err != nil {
		return nil, 0, errDatabase
	}
	defer rows.Close()
	migrated := map[string]string{}
	enabled := 0
	for rows.Next() {
		var b PackBinding
		if rows.Scan(&b.BindingID, &b.BindingRevision, &b.PackRef.InstalledPackID, &b.PackRef.PackVersion,
			&b.Enabled, &b.Removed, &b.Order, &b.OnceEpoch) != nil ||
			b.BindingID == "" || !utf8.ValidString(b.BindingID) || b.BindingRevision < 1 || b.OnceEpoch < 1 ||
			b.Order < 0 {
			return nil, 0, errDatabase
		}
		if b.Enabled {
			enabled++
		}
		migrated[b.BindingID] = b.PackRef.InstalledPackID
		b.PackRef.InstalledPackID = m.packIDs[b.PackRef.InstalledPackID]
		// Cast imports are grants tied to a different authoring domain.
		// Do not adopt the old operation references or copy its journal.
		if _, err := catalog.tx.ExecContext(ctx, `INSERT INTO gameplay_bindings
			(binding_id,scope,target,revision,installed_pack_id,pack_version,enabled,removed,
			 sort_order,once_epoch,aliases_json,cast_imports_json)
			VALUES(?,?,?,?,?,?,?,?,?,?,'{}','{}')`, b.BindingID, scope.Kind, target, b.BindingRevision,
			b.PackRef.InstalledPackID, b.PackRef.PackVersion, m.enableBindings && b.Enabled,
			b.Removed, b.Order, b.OnceEpoch); err != nil {
			return nil, 0, legacyBindingWriteError(err)
		}
		if err := copyBindingSources(ctx, old, catalog, b, columns); err != nil {
			return nil, 0, err
		}
	}
	if rows.Err() != nil {
		return nil, 0, errDatabase
	}
	return migrated, enabled, nil
}

// An alias can point forward into another scope. Resolve it only once all
// collisions are known, never against a same-ID binding in the destination.
func (m *migration) copyBindingAliases(ctx context.Context, old, tx *sql.Tx) error {
	rows, err := old.QueryContext(ctx, "SELECT binding_id, aliases_json FROM gameplay_bindings")
	if err != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var raw []byte
		if rows.Scan(&id, &raw) != nil {
			return errDatabase
		}
		if _, copied := m.migratedBindings[id]; !copied {
			continue
		}
		var aliases storyObject
		if !utf8.Valid(raw) || json.Unmarshal(raw, &aliases) != nil || aliases == nil {
			return errDatabase
		}
		for key, value := range aliases {
			target, ok := value.(string)
			if !ok {
				return errDatabase
			}
			if _, copied := m.migratedBindings[target]; !copied {
				delete(aliases, key)
				m.preview.SkippedAliases++
			}
		}
		if len(aliases) > 0 {
			if _, err := tx.ExecContext(ctx, "UPDATE gameplay_bindings SET aliases_json=? WHERE binding_id=?", string(encoded(aliases)), id); err != nil {
				return cmp.Or(ctx.Err(), errPackStorage)
			}
		}
	}
	if rows.Err() != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	return nil
}

func copyBindingSources(ctx context.Context, old *sql.Tx, catalog bindingCatalog, b PackBinding, columns string) error {
	version, err := catalog.version(b.PackRef)
	if err != nil {
		return err
	}
	missing := maps.Clone(version.contains)
	rows, err := old.QueryContext(ctx, `SELECT kind,resource_local_id,entry_local_id,stable_id,`+columns+
		` FROM gameplay_source_ids WHERE binding_id=? ORDER BY rowid`, b.BindingID)
	if err != nil {
		return errDatabase
	}
	defer rows.Close()
	for rows.Next() {
		var key bindingSourceKey
		var stable string
		var epoch sql.NullInt64
		var policy sql.NullString
		if rows.Scan(&key.kind, &key.resource, &key.entry, &stable, &epoch, &policy) != nil ||
			key.kind == "" || key.resource == "" || stable == "" || !utf8.ValidString(stable) ||
			!utf8.ValidString(key.kind) || !utf8.ValidString(key.resource) || !utf8.ValidString(key.entry) ||
			epoch.Valid != policy.Valid {
			return errDatabase
		}
		if policy.Valid {
			var value fields
			if epoch.Int64 < 1 || epoch.Int64 > int64(b.OnceEpoch) || !utf8.ValidString(policy.String) ||
				json.Unmarshal([]byte(policy.String), &value) != nil || value == nil {
				return errDatabase
			}
		}
		delete(missing, key)
		if _, err := catalog.tx.ExecContext(ctx, `INSERT INTO gameplay_source_ids
			(binding_id,kind,resource_local_id,entry_local_id,stable_id,wi_policy_epoch,wi_policy_json)
			VALUES(?,?,?,?,?,?,?)`, b.BindingID, key.kind, key.resource, key.entry, stable, epoch, policy); err != nil {
			return legacyBindingWriteError(err)
		}
	}
	// Historical rows for absent entries must survive future re-selection.
	// Current entries, on the other hand, cannot be assigned fresh identities.
	if rows.Err() != nil || len(missing) != 0 {
		return errDatabase
	}
	return nil
}

func legacyBindingWriteError(err error) error {
	if errors.Is(err, sqlite3.CONSTRAINT_PRIMARYKEY) || errors.Is(err, sqlite3.CONSTRAINT_UNIQUE) {
		return errPackConflict
	}
	return errPackStorage
}
