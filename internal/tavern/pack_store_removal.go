package tavern

import (
	"database/sql"
	"encoding/json"
	"errors"
)

func (s packStore) remove(ref PackRef, expected PackRevision, operationID string) (PackRemoval, error) {
	if operationID == "" {
		return PackRemoval{}, errPackInvalid
	}
	// The field order and escaping are part of Dart's persisted request identity.
	request, _ := directJSON(struct {
		Ref         PackRef      `json:"ref"`
		Expected    PackRevision `json:"expected"`
		OperationID string       `json:"operationId"`
	}{ref, expected, operationID})

	tx, err := s.db.Begin()
	if err != nil {
		return PackRemoval{}, errPackStorage
	}
	defer tx.Rollback()
	// A committed request can be replayed even after rotating the domain.
	var kind, previous string
	var recorded []byte
	err = tx.QueryRow(`SELECT kind, request_json, result_json FROM gameplay_operations
		WHERE domain_id = ? AND operation_id = ?`, expected.DomainID, operationID).Scan(&kind, &previous, &recorded)
	if err == nil {
		if kind != "remove_version" || previous != request {
			return PackRemoval{}, errPackOperation
		}
		var result PackRemoval
		if json.Unmarshal(recorded, &result) != nil || result.Ref != ref || result.OperationID != operationID ||
			result.Availability.DomainID != expected.DomainID {
			return PackRemoval{}, errPackStorage
		}
		return result, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return PackRemoval{}, errPackStorage
	}

	var domain string
	if tx.QueryRow(packDomainSQL).Scan(&domain) != nil {
		return PackRemoval{}, errPackStorage
	}
	if domain != expected.DomainID {
		return PackRemoval{}, errPackRevision
	}
	var revision int
	var removed bool
	err = tx.QueryRow(`SELECT availability_revision, removed FROM gameplay_pack_versions
		WHERE installed_pack_id = ? AND pack_version = ?`, ref.InstalledPackID, ref.PackVersion).Scan(&revision, &removed)
	if errors.Is(err, sql.ErrNoRows) {
		return PackRemoval{}, errPackMissing
	}
	if err != nil {
		return PackRemoval{}, errPackStorage
	}
	if revision != expected.Revision {
		return PackRemoval{}, errPackRevision
	}
	result := PackRemoval{Ref: ref, OperationID: operationID, Availability: expected, Changed: !removed}
	if result.Changed {
		result.Availability.Revision++
		if _, err = tx.Exec(`UPDATE gameplay_pack_versions SET removed = 1, availability_revision = ?
			WHERE installed_pack_id = ? AND pack_version = ?`, result.Availability.Revision, ref.InstalledPackID, ref.PackVersion); err != nil {
			return PackRemoval{}, errPackStorage
		}
	}
	receipt, _ := directJSON(result)
	if _, err := tx.Exec(`INSERT INTO gameplay_operations(domain_id, operation_id, kind, request_json, result_json)
		VALUES(?, ?, 'remove_version', ?, ?)`, domain, operationID, request, receipt); err != nil || tx.Commit() != nil {
		return PackRemoval{}, errPackStorage
	}
	return result, nil
}
