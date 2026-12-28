package tavern

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"os"
	"path/filepath"
)

type legacyMediaCheck struct {
	owner, domain, draftID string
	revision               int64
	card, identity         [32]byte
}

func checkLegacyMedia(owner string, src storyObject) *legacyMediaCheck {
	auth, _ := src["authorityRevision"].(storyObject)
	if src["sourceFormat"] != "charx" || auth == nil {
		return nil
	}
	revision, _ := storyInt(auth["revision"])
	return &legacyMediaCheck{
		owner: owner, domain: auth["domainId"].(string), revision: revision,
		card: sha256.Sum256([]byte(src["rawText"].(string))), identity: sha256.Sum256([]byte(src["identityText"].(string))),
	}
}

// The source revision belongs to Dart's database. Retain only a local
// fingerprint binding this exact draft to its unchanged imported character.
// No media bytes, original IDs or write authority are migrated here.
func (m *migration) stageAuthorMedia(ctx context.Context, db *sql.DB, checks []*legacyMediaCheck) error {
	if len(checks) == 0 || m.preview.Version < 11 {
		return nil
	}
	payload, join, tables := "r.raw_text", "", 2
	if m.preview.Version >= 17 {
		payload = "COALESCE(p.raw_text,r.raw_text)"
		join = " LEFT JOIN authoring_payloads p ON p.payload_id=r.raw_text_id"
		tables++
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pragma_table_list WHERE schema='main' AND type='table'
		AND name IN ('authoring_domain','authoring_resources','authoring_payloads')`).Scan(&count); err != nil || count != tables {
		return ctx.Err()
	}
	// A missing or incomplete authority disables media only. The draft's
	// captured declaration and books do not require current-source authority.
	sqlText := "SELECT " + payload + ",r.identity_text FROM authoring_resources r" + join + `
		JOIN authoring_domain d ON d.singleton=1 WHERE d.domain_id=? AND r.physical_resource_id=?
		AND r.revision=? AND r.present=1 AND r.pending_operation_id IS NULL`
	for _, c := range checks {
		if err := ctx.Err(); err != nil {
			return err
		}
		var card, identity []byte
		err := db.QueryRowContext(ctx, sqlText, c.domain, "character:"+c.owner, c.revision).Scan(&card, &identity)
		if err != nil || sha256.Sum256(card) != c.card || sha256.Sum256(identity) != c.identity {
			continue
		}
		src := m.cards[c.owner]
		current, err := os.ReadFile(filepath.Join(src.path, "card.json"))
		if err != nil || sha256.Sum256(current) != c.card {
			continue
		}
		meta, err := os.ReadFile(filepath.Join(src.path, "library.json"))
		if err != nil || sha256.Sum256(meta) != c.identity {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(src.path, "card"))
		if err != nil || format(raw) != "charx" {
			continue
		}
		proof := mediaProof(c.draftID, c.card, c.identity, sha256.Sum256(raw))
		if _, err := m.stageAuthorFile(src.destination, c.draftID+".media", proof[:]); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func mediaProof(draftID string, card, identity, archive [32]byte) [32]byte {
	return sha256.Sum256(encoded([]any{draftID, card, identity, archive}))
}
