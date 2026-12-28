package tavern

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Only resolve a reference in the database that owns the chat. A missing
// or unverifiable snapshot leaves that branch read-only, even if the same
// pack is installed locally.
func readLegacyPackConfig(ctx context.Context, db *sql.DB, id string, chat oldChat, isGroup bool) (packStorySnapshot, bool, error) {
	var zero packStorySnapshot
	if len(id) != 2*sha256.Size {
		return zero, false, nil
	}
	var available bool
	err := db.QueryRowContext(ctx, `SELECT count(*)=4
		FROM pragma_table_list t JOIN pragma_table_info(t.name,t.schema) c
		WHERE t.schema='main' AND t.type='table' AND t.name='gameplay_effective_configs'
		AND (c.name='config_id' AND c.pk=1 OR c.name IN ('source_vector_json','effective_definitions_json','source_map_json'))`).Scan(&available)
	if err != nil {
		return zero, false, cmp.Or(ctx.Err(), errDatabase)
	}
	if !available {
		return zero, false, nil
	}
	var vector, definitions, mapping []byte
	err = db.QueryRowContext(ctx, `SELECT source_vector_json,effective_definitions_json,source_map_json
		FROM gameplay_effective_configs WHERE config_id=? COLLATE BINARY
		AND typeof(source_vector_json)='text' AND typeof(effective_definitions_json)='text'
		AND typeof(source_map_json)='text'`, id).Scan(&vector, &definitions, &mapping)
	if err == sql.ErrNoRows {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, cmp.Or(ctx.Err(), errDatabase)
	}
	for _, raw := range [][]byte{vector, definitions, mapping} {
		if !utf8.Valid(raw) || !json.Valid(raw) {
			return zero, false, nil
		}
	}
	v, _ := storyJSON(vector).(storyObject)
	d, _ := storyJSON(definitions).(storyObject)
	identity, _ := v["identity"].(storyObject)
	// Chat creation captures a null id, but only persists it on schema
	// initialization. Such configurations cannot be stateless stories.
	if !storyVersionOne(v["v"]) || !storyVersionOne(d["v"]) || !storyVersionOne(identity["v"]) ||
		identity["hostCharacterId"] != chat.character || identity["chatId"] != chat.id || identity["isGroup"] != isGroup ||
		!storyFinite(identity) || !stateEqual(v["sources"], identity["sources"]) {
		return zero, false, nil
	}
	for _, key := range []string{"effective", "definitions", "fieldSources", "conflicts"} {
		if !stateEqual(d[key], identity[key]) {
			return zero, false, nil
		}
	}
	story := legacyConfigStory(identity, storyJSON(mapping))
	if story == nil {
		return zero, false, nil
	}
	sum := legacyConfigDigest(identity)
	if hex.EncodeToString(sum[:]) != id {
		return zero, false, nil
	}
	return packStorySnapshot{Sources: sum, Story: story}, true, nil
}

func legacyConfigDigest(identity storyObject) [32]byte {
	var out strings.Builder
	writeStoryCanonical(&out, legacyConfigNumbers(identity))
	return sha256.Sum256([]byte(out.String()))
}

// Dart's _directorHash sorts keys like a story fingerprint, but retains
// integral doubles (including -0.0). Consume the private decoded identity
// after mirror checks so the ordinary story canonicalizer can do the rest.
func legacyConfigNumbers(value any) any {
	switch v := value.(type) {
	case storyObject:
		for k, item := range v {
			v[k] = legacyConfigNumbers(item)
		}
	case []any:
		for i, item := range v {
			v[i] = legacyConfigNumbers(item)
		}
	case json.Number:
		if _, err := v.Int64(); err != nil {
			f, _ := v.Float64()
			if f == math.Trunc(f) && math.Abs(f) < 0x1p53 {
				return json.RawMessage(strconv.FormatFloat(f, 'f', 1, 64))
			}
		}
	}
	return value
}
