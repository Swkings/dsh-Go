package tavern

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
)

const packBindingSchema = `
CREATE TABLE IF NOT EXISTS gameplay_scopes (
  scope TEXT NOT NULL,
  target TEXT NOT NULL,
  revision INTEGER NOT NULL CHECK (revision > 0),
  PRIMARY KEY (scope, target)
);
CREATE TABLE IF NOT EXISTS gameplay_bindings (
  binding_id TEXT NOT NULL PRIMARY KEY,
  scope TEXT NOT NULL,
  target TEXT NOT NULL,
  revision INTEGER NOT NULL CHECK (revision > 0),
  installed_pack_id TEXT NOT NULL,
  pack_version TEXT NOT NULL,
  enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
  removed INTEGER NOT NULL CHECK (removed IN (0, 1)),
  sort_order INTEGER NOT NULL CHECK (sort_order >= 0),
  once_epoch INTEGER NOT NULL CHECK (once_epoch > 0),
  aliases_json TEXT NOT NULL,
  cast_imports_json TEXT NOT NULL DEFAULT '{}',
  FOREIGN KEY (scope, target) REFERENCES gameplay_scopes(scope, target),
  FOREIGN KEY (installed_pack_id, pack_version)
    REFERENCES gameplay_pack_versions(installed_pack_id, pack_version)
);
CREATE INDEX IF NOT EXISTS gameplay_bindings_scope ON gameplay_bindings(scope, target, sort_order);
CREATE TABLE IF NOT EXISTS gameplay_source_ids (
  binding_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  resource_local_id TEXT NOT NULL,
  entry_local_id TEXT NOT NULL,
  stable_id TEXT NOT NULL UNIQUE,
  wi_policy_epoch INTEGER,
  wi_policy_json TEXT,
  PRIMARY KEY (binding_id, kind, resource_local_id, entry_local_id),
  FOREIGN KEY (binding_id) REFERENCES gameplay_bindings(binding_id)
);`

func (s packStore) scope(scope PackScope) (PackSnapshot, error) {
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return PackSnapshot{}, errPackStorage
	}
	defer tx.Rollback()
	return readPackScope(tx, scope)
}

func readPackScope(tx *sql.Tx, scope PackScope) (PackSnapshot, error) {
	result := PackSnapshot{Scope: scope, Bindings: []PackBinding{}, Issues: []storyObject{}}
	var installed bool
	if tx.QueryRow(packDomainSQL).Scan(&result.Token.DomainID) != nil ||
		tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name='gameplay_scopes')").Scan(&installed) != nil {
		return PackSnapshot{}, errPackStorage
	}
	if !installed {
		return result, nil
	}
	err := tx.QueryRow("SELECT revision FROM gameplay_scopes WHERE scope = ? AND target = ?", scope.Kind, scope.TargetID).
		Scan(&result.Token.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return PackSnapshot{}, errPackStorage
	}
	rows, err := tx.Query(`SELECT b.binding_id, b.revision, b.installed_pack_id, b.pack_version,
		b.enabled, b.removed, b.sort_order, b.once_epoch, b.aliases_json, b.cast_imports_json, v.removed
		FROM gameplay_bindings b LEFT JOIN gameplay_pack_versions v
		ON v.installed_pack_id = b.installed_pack_id AND v.pack_version = b.pack_version
		WHERE b.scope = ? AND b.target = ? ORDER BY b.sort_order, b.rowid`, scope.Kind, scope.TargetID)
	if err != nil {
		return PackSnapshot{}, errPackStorage
	}
	defer rows.Close()
	for rows.Next() {
		var b PackBinding
		var aliases, imports []byte
		var removed sql.NullBool
		if rows.Scan(&b.BindingID, &b.BindingRevision, &b.PackRef.InstalledPackID, &b.PackRef.PackVersion,
			&b.Enabled, &b.Removed, &b.Order, &b.OnceEpoch, &aliases, &imports, &removed) != nil ||
			json.Unmarshal(aliases, &b.Aliases) != nil || json.Unmarshal(imports, &b.CastImports) != nil {
			return PackSnapshot{}, errPackStorage
		}
		if err := checkBindingCasts(tx, b, false, &result); err != nil {
			return PackSnapshot{}, err
		}
		if !removed.Valid || removed.Bool {
			result.Issues = append(result.Issues, bindingVersionIssue(b, !removed.Valid))
		}
		result.Bindings = append(result.Bindings, b)
	}
	if rows.Err() != nil {
		return PackSnapshot{}, errPackStorage
	}
	for i := range result.Bindings {
		if err := readBindingSources(tx, &result.Bindings[i]); err != nil {
			return PackSnapshot{}, err
		}
	}
	return result, nil
}

func bindingVersionIssue(b PackBinding, missing bool) storyObject {
	code := "version_unavailable"
	if missing {
		code = "version_not_found"
	}
	return storyObject{"code": code, "bindingId": b.BindingID, "packRef": storyObject{
		"installedPackId": b.PackRef.InstalledPackID, "packVersion": b.PackRef.PackVersion,
	}}
}

func readBindingSources(tx *sql.Tx, b *PackBinding) error {
	rows, err := tx.Query(`SELECT kind, resource_local_id, entry_local_id, stable_id, coalesce(wi_policy_epoch, 0), wi_policy_json
		FROM gameplay_source_ids WHERE binding_id = ? ORDER BY rowid`, b.BindingID)
	if err != nil {
		return errPackStorage
	}
	defer rows.Close()
	b.SourceMap = []PackSource{}
	for rows.Next() {
		var src PackSource
		var raw []byte
		if rows.Scan(&src.Kind, &src.ResourceLocalID, &src.EntryLocalID, &src.StableID, &src.WIPolicyEpoch, &raw) != nil {
			return errPackStorage
		}
		if raw != nil {
			src.WIPolicy, _ = storyJSON(raw).(storyObject)
			if src.WIPolicy == nil {
				return errPackStorage
			}
		}
		b.SourceMap = append(b.SourceMap, src)
	}
	if rows.Err() != nil {
		return errPackStorage
	}
	return nil
}

func (s packStore) updateScope(scope PackScope, expected PackRevision, operationID string, edits []PackEdit, preview bool) (PackReceipt, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return PackReceipt{}, errPackStorage
	}
	defer tx.Rollback()
	return updatePackScope(tx, scope, expected, operationID, edits, preview)
}

func updatePackScope(tx *sql.Tx, scope PackScope, expected PackRevision, operationID string, edits []PackEdit, preview bool) (PackReceipt, error) {
	if operationID == "" || expected.DomainID == "" || expected.Revision < 0 {
		return PackReceipt{}, errPackEdit
	}
	var request string
	if !preview {
		request = bindingRequest(scope, expected, operationID, edits)
		recorded, err := replayBinding(tx, expected.DomainID, operationID, request)
		if err != nil {
			return PackReceipt{}, err
		}
		if recorded != nil {
			return *recorded, nil
		}
	}
	before, err := readPackScope(tx, scope)
	if err != nil {
		return PackReceipt{}, err
	}
	if before.Token != expected {
		return PackReceipt{}, errPackRevision
	}
	result, err := editPackScope(tx, before, operationID, edits)
	if err != nil {
		return PackReceipt{}, err
	}
	if result.Changed {
		if err := savePackScope(tx, before, result.Snapshot); err != nil {
			return PackReceipt{}, err
		}
	}
	if preview {
		return result, nil
	}
	// Even an unchanged operation occupies its domain-local ID. Previews
	// exercise the same SQL writes but leave neither bindings nor a receipt.
	snapshot := result.Snapshot
	raw, err := directJSON(storyObject{
		"operationId": result.OperationID, "createdBindings": result.CreatedBindings,
		"changed": result.Changed, "resourceChanges": result.ResourceChanges,
		"snapshot": storyObject{
			"scope": bindingScopeJSON(snapshot.Scope), "token": snapshot.Token,
			"bindings": snapshot.Bindings, "issues": snapshot.Issues,
		},
	})
	if err != nil {
		return PackReceipt{}, errPackStorage
	}
	if _, err := tx.Exec(`INSERT INTO gameplay_operations(domain_id, operation_id, kind, request_json, result_json)
		VALUES(?, ?, 'update_scope', ?, ?)`, expected.DomainID, operationID, request, raw); err != nil || tx.Commit() != nil {
		return PackReceipt{}, errPackStorage
	}
	return result, nil
}

func replayBinding(tx *sql.Tx, domain, operationID, request string) (*PackReceipt, error) {
	var kind string
	var saved, raw []byte
	err := tx.QueryRow(`SELECT kind, request_json, result_json FROM gameplay_operations
		WHERE domain_id = ? AND operation_id = ?`, domain, operationID).Scan(&kind, &saved, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errPackStorage
	}
	if kind != "update_scope" || !stateEqual(storyJSON(saved), storyJSON([]byte(request))) {
		return nil, errPackOperation
	}
	var result PackReceipt
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&result) != nil || result.OperationID != operationID || result.Snapshot.Token.DomainID != domain {
		return nil, errPackStorage
	}
	for i := range result.Snapshot.Bindings {
		// Older Dart receipts omit this member entirely.
		if result.Snapshot.Bindings[i].CastImports == nil {
			result.Snapshot.Bindings[i].CastImports = map[string]PackCastRef{}
		}
	}
	for _, row := range result.ResourceChanges {
		for _, key := range []string{"beforeEpoch", "afterEpoch"} {
			if n, ok := row[key].(json.Number); ok {
				epoch, err := n.Int64()
				if err != nil {
					return nil, errPackStorage
				}
				row[key] = int(epoch)
			}
		}
	}
	return &result, nil
}

func savePackScope(tx *sql.Tx, before, after PackSnapshot) error {
	if _, err := tx.Exec(packBindingSchema); err != nil {
		return errPackStorage
	}
	scope := after.Scope
	if _, err := tx.Exec(`INSERT INTO gameplay_scopes(scope, target, revision) VALUES(?, ?, ?)
		ON CONFLICT(scope, target) DO UPDATE SET revision=excluded.revision`, scope.Kind, scope.TargetID, after.Token.Revision); err != nil {
		return errPackStorage
	}
	prior := make(map[string]PackBinding, len(before.Bindings))
	for _, b := range before.Bindings {
		prior[b.BindingID] = b
	}
	for _, b := range after.Bindings {
		old := prior[b.BindingID]
		if b.BindingRevision == old.BindingRevision {
			continue
		}
		// Leave untouched JSON intact when changing an unrelated property.
		if _, err := tx.Exec(`INSERT INTO gameplay_bindings
			(binding_id, scope, target, revision, installed_pack_id, pack_version,
			 enabled, removed, sort_order, once_epoch, aliases_json, cast_imports_json)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(binding_id) DO UPDATE SET revision=excluded.revision, pack_version=excluded.pack_version,
			 enabled=excluded.enabled, removed=excluded.removed, sort_order=excluded.sort_order, once_epoch=excluded.once_epoch,
			 aliases_json=CASE WHEN ? THEN excluded.aliases_json ELSE aliases_json END,
			 cast_imports_json=CASE WHEN ? THEN excluded.cast_imports_json ELSE cast_imports_json END`,
			b.BindingID, scope.Kind, scope.TargetID, b.BindingRevision, b.PackRef.InstalledPackID, b.PackRef.PackVersion,
			b.Enabled, b.Removed, b.Order, b.OnceEpoch, string(encoded(b.Aliases)), string(encoded(b.CastImports)),
			!maps.Equal(old.Aliases, b.Aliases), !maps.Equal(old.CastImports, b.CastImports)); err != nil {
			return errPackStorage
		}
		for i, src := range b.SourceMap {
			if i < len(old.SourceMap) && src.WIPolicyEpoch == old.SourceMap[i].WIPolicyEpoch {
				continue
			}
			var epoch, policy any
			if src.WIPolicy != nil {
				epoch, policy = src.WIPolicyEpoch, string(encoded(src.WIPolicy))
			}
			if _, err := tx.Exec(`INSERT INTO gameplay_source_ids
				(binding_id, kind, resource_local_id, entry_local_id, stable_id, wi_policy_epoch, wi_policy_json)
				VALUES(?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(binding_id, kind, resource_local_id, entry_local_id) DO UPDATE SET
				wi_policy_epoch=excluded.wi_policy_epoch, wi_policy_json=excluded.wi_policy_json`,
				b.BindingID, src.Kind, src.ResourceLocalID, src.EntryLocalID, src.StableID, epoch, policy); err != nil {
				return errPackStorage
			}
		}
	}
	return nil
}
