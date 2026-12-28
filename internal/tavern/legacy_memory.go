package tavern

import (
	"bytes"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"unicode/utf8"
)

func readLegacyMemories(ctx context.Context, db *sql.DB, chatID string, version int, at int64) (*directorMemories, error) {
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
	query := `SELECT id,entry_json FROM memories WHERE chat_id=? COLLATE BINARY
		AND typeof(id)='text' AND typeof(entry_json)='text'`
	if hasOrigin {
		query += " AND origin='legacy' COLLATE BINARY"
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY rowid", chatID)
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
		if rows.Scan(&row.ID, &text) != nil {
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
		if _, ok := row.worldEntry(m.BookID); ok {
			m.Rows = append(m.Rows, row)
		}
	}
	if rows.Err() != nil {
		return nil, cmp.Or(ctx.Err(), errDatabase)
	}
	if len(m.Rows) == 0 {
		return nil, nil
	}
	return m, nil
}

func (r directorMemory) worldEntry(book string) (worldEntry, bool) {
	if !bytes.HasPrefix(bytes.TrimSpace(r.Entry), []byte("{")) {
		return worldEntry{}, false
	}
	raw := worldFields(r.Entry)
	if raw.values["key"] == nil && raw.values["keywords"] != nil {
		raw.set("key", raw.values["keywords"])
	}
	if raw.values["constant"] == nil && raw.values["pinned"] != nil {
		raw.set("constant", raw.values["pinned"])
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
