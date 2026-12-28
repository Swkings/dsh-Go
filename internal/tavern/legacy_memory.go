package tavern

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"unicode/utf8"
)

func readLegacyMemories(ctx context.Context, db *sql.DB, chatID string, version int, at int64, index map[string]int) (*directorMemories, error) {
	var available, hasOrigin bool
	err := db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE c.name IN ('id','chat_id','entry_json'))=3,
		count(*) FILTER (WHERE c.name='origin' COLLATE NOCASE)=1
		FROM pragma_table_list t JOIN pragma_table_info(t.name,t.schema) c
		WHERE t.schema='main' AND t.type='table' AND t.name='memories'`).Scan(&available, &hasOrigin)
	if err != nil {
		return nil, cmp.Or(ctx.Err(), errDatabase)
	}
	// Only schema 7 and earlier predate origin. A remember fact needs
	// source version and ancestry checks and cannot become chat-wide.
	if !available || !hasOrigin && version >= 8 {
		return nil, nil
	}
	source, filter := "NULL", ""
	if hasOrigin {
		filter = " AND origin='legacy' COLLATE BINARY"
		if version >= 8 {
			// Map only a live, bound token. A matching message body or a reused
			// node ID does not establish its sequence, epoch or content version.
			source = "CASE WHEN origin='remember' THEN source_node_id END"
			filter = ` AND (origin='legacy' COLLATE BINARY OR (
				origin='remember' COLLATE BINARY AND source_validity='bound' COLLATE BINARY
				AND typeof(source_node_id)='text' AND source_live_node_id=source_node_id COLLATE BINARY
				AND typeof(source_seq)='integer' AND typeof(source_epoch)='integer'
				AND typeof(source_content_version)='integer'
				AND EXISTS(SELECT 1 FROM nodes n WHERE n.id=m.source_node_id COLLATE BINARY
					AND n.chat_id=m.chat_id COLLATE BINARY AND n.deleted_by IS NULL
					AND n.seq=m.source_seq AND n.source_epoch=m.source_epoch
					AND n.content_version=m.source_content_version)))`
		}
	}
	query := "SELECT id,entry_json," + source + ` FROM memories m WHERE chat_id=? COLLATE BINARY
		AND typeof(id)='text' AND typeof(entry_json)='text'` + filter + " ORDER BY m.rowid"
	rows, err := db.QueryContext(ctx, query, chatID)
	if err != nil {
		return nil, cmp.Or(ctx.Err(), errDatabase)
	}
	defer rows.Close()
	m := &directorMemories{BookID: "dshgo:memory:" + chatID}
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var row directorMemory
		var text string
		var sourceID sql.NullString
		if rows.Scan(&row.ID, &text, &sourceID) != nil {
			return nil, cmp.Or(ctx.Err(), errDatabase)
		}
		row.Entry = json.RawMessage(text)
		if row.ID == "" || !utf8.ValidString(row.ID) || !utf8.Valid(row.Entry) || !json.Valid(row.Entry) {
			continue
		}
		obj, _ := storyJSON(row.Entry).(storyObject)
		if obj == nil || !storyFinite(obj) {
			continue
		}
		if expires := obj["expiresAt"]; expires != nil {
			stamp, ok := storyInt(expires)
			if !ok || stamp <= at {
				continue
			}
			row.ExpiresAt = stamp
		}
		if sourceID.Valid {
			row.Source = index[sourceID.String]
			if row.Source == 0 {
				continue
			}
		}
		if _, ok := row.worldEntry(m.BookID); ok {
			if sourceID.Valid {
				m.Facts = append(m.Facts, row)
			} else {
				m.Rows = append(m.Rows, row)
			}
		}
	}
	if rows.Err() != nil {
		return nil, cmp.Or(ctx.Err(), errDatabase)
	}
	if len(m.Rows) == 0 && len(m.Facts) == 0 {
		return nil, nil
	}
	return m, nil
}

func (r directorMemory) worldEntry(book string) (worldEntry, bool) {
	if !bytes.HasPrefix(bytes.TrimSpace(r.Entry), []byte("{")) {
		return worldEntry{}, false
	}
	raw := worldFields(r.Entry)
	if r.Source != 0 {
		raw.set("position", encoded(0))
	} else {
		if raw.values["key"] == nil && raw.values["keywords"] != nil {
			raw.set("key", raw.values["keywords"])
		}
		if raw.values["constant"] == nil && raw.values["pinned"] != nil {
			raw.set("constant", raw.values["pinned"])
		}
	}
	raw.set("uid", encoded(r.ID))
	raw.set("world", encoded(book))
	// Preserve all original fields and order for ST timers. Only exact
	// native names may affect activation (JSON struct matching folds case).
	wire := fields{}
	for _, key := range []string{
		"key", "keysecondary", "content", "constant", "disable", "selective", "selectiveLogic",
		"caseSensitive", "matchWholeWords", "scanDepth", "order", "position", "depth", "role", "outletName",
		"useProbability", "probability", "ignoreBudget", "excludeRecursion", "preventRecursion", "delayUntilRecursion",
		"sticky", "cooldown", "delay", "group", "groupOverride", "groupWeight", "useGroupScoring", "triggers",
		"characterFilter", "matchPersonaDescription", "matchCharacterDescription", "matchCharacterPersonality",
		"matchCharacterDepthPrompt", "matchScenario", "matchCreatorNotes", "use_regex",
	} {
		if value := raw.values[key]; value != nil {
			wire[key] = value
		}
	}
	if v := raw.values["case_sensitive"]; v != nil && string(v) != "null" {
		wire["caseSensitive"] = v
	}
	entry := worldEntry{Order: 100, Depth: 4, Probability: 100, GroupWeight: 100, uid: r.ID, raw: raw}
	if json.Unmarshal(encoded(wire), &entry) != nil {
		return worldEntry{}, false
	}
	return entry, true
}
