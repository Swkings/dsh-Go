package tavern

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"unicode/utf8"
)

// Older exports may omit this optional history or its audit columns.
func hasLegacyRuns(ctx context.Context, db *sql.DB) (bool, error) {
	var available bool
	err := db.QueryRowContext(ctx, `SELECT count(*)=5
		FROM pragma_table_list t JOIN pragma_table_info(t.name,t.schema) c
		WHERE t.schema='main' AND t.type='table' AND t.name='agent_runs'
		AND c.name IN ('chat_id','node_id','kind','at','result_json')`).Scan(&available)
	if err != nil {
		return false, cmp.Or(ctx.Err(), errDatabase)
	}
	return available, nil
}

func readLegacyRuns(ctx context.Context, db *sql.DB, chatID string, index map[string]int) ([]AgentRun, error) {
	// Preserve insertion order even when the wall clock moved backwards.
	// Only nodes retained in this chat's tree can still anchor a run.
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN typeof(node_id)='text' THEN node_id END,kind,at,result_json
		FROM agent_runs WHERE chat_id=? AND typeof(at)='integer' AND typeof(kind)='text'
		AND typeof(result_json) IN ('null','text') ORDER BY rowid`, chatID)
	if err != nil {
		return nil, cmp.Or(ctx.Err(), errDatabase)
	}
	defer rows.Close()
	var runs []AgentRun
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var nodeID, raw sql.NullString
		var kind string
		var at int64
		if rows.Scan(&nodeID, &kind, &at, &raw) != nil {
			return nil, cmp.Or(ctx.Err(), errDatabase)
		}
		var result storyObject
		if raw.Valid && (!utf8.ValidString(raw.String) || json.Unmarshal([]byte(raw.String), &result) != nil || result == nil) {
			// A damaged result must not appear as a committed operation.
			continue
		}
		runs = append(runs, summarizeRun(kind, at, index[nodeID.String], result))
	}
	if rows.Err() != nil {
		return nil, cmp.Or(ctx.Err(), errDatabase)
	}
	return runs, nil
}
