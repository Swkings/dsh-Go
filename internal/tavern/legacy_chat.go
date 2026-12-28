package tavern

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

type oldChat struct {
	id, character, title, metadata, settings string
	root, leaf                               sql.NullString
	persona, preset                          sql.NullString
	at                                       int64
	hasRuns                                  bool
}

var errDatabase = errors.New("tavern/invalid-legacy-database")

func (m *migration) readDatabase(ctx context.Context) error {
	uri := sqliteFileURI(filepath.Join(m.snapshot, legacyDB), "mode=ro&immutable=1&_pragma=query_only(1)&_pragma=trusted_schema(0)")
	db, err := sql.Open("sqlite3", uri)
	if err != nil {
		return errDatabase
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var version, valid int
	var check string
	if db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version) != nil || version < 1 || version > 18 ||
		m.preview.Version > 0 && m.preview.Version != version {
		return errDatabase
	}
	m.preview.Version = version
	if db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&check) != nil || check != "ok" ||
		db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&valid) != nil || valid != 0 ||
		db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pragma_table_list WHERE schema='main' AND type='table' AND name IN ('chats','nodes')").Scan(&valid) != nil || valid != 2 {
		return errDatabase
	}
	if err := m.stagePacks(ctx, db); err != nil {
		return err
	}
	if err := m.stageAuthorDrafts(ctx, db); err != nil {
		return err
	}
	hasRuns, err := hasLegacyRuns(ctx, db)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, "SELECT id,character_id,title,selected_root_id,current_leaf_id,updated_at,metadata,settings,persona_id,preset_id FROM chats ORDER BY id")
	if err != nil {
		return errDatabase
	}
	defer rows.Close()
	var chats []oldChat
	for rows.Next() {
		c := oldChat{hasRuns: hasRuns}
		if rows.Scan(&c.id, &c.character, &c.title, &c.root, &c.leaf, &c.at, &c.metadata, &c.settings, &c.persona, &c.preset) != nil || c.id == "" {
			return errDatabase
		}
		chats = append(chats, c)
	}
	if rows.Err() != nil {
		return errDatabase
	}
	defaults, err := readWorldDefaults(m.snapshot)
	if err != nil {
		return err
	}
	if err = m.stageGlobals(defaults.Globals); err != nil {
		return err
	}
	if err = m.loadPrompts(ctx, db, defaults); err != nil {
		return err
	}
	if err = m.stageRegexDefaults(&defaults); err != nil {
		return err
	}
	for _, chat := range chats {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := m.stageChat(ctx, db, chat, defaults); err != nil {
			return err
		}
	}
	return nil
}

// Older stores persisted pending streams separately. Select the checkpoint
// the Dart startup migration would adopt. Never run its cleanup SQL here.
func readNodes(ctx context.Context, db *sql.DB, version int, chat oldChat, header fields, index map[string]int) (tree, error) {
	body := "text,reasoning"
	filter := ""
	pending, report := "0", "NULL"
	if version >= 4 {
		pending = "stream_text IS NOT NULL"
		body = "COALESCE(stream_text,text),COALESCE(stream_reasoning,reasoning)"
	}
	if version >= 5 {
		filter = " AND deleted_by IS NULL"
		report = "reported_usage"
	}
	speakerColumn := "NULL"
	if version >= 7 {
		speakerColumn = "speaker_character_id"
	}
	rows, err := db.QueryContext(ctx, "SELECT id,parent_id,selected_child_id,depth,role,speaker,"+body+",at,hidden,extra,original,"+speakerColumn+","+pending+","+report+" FROM nodes WHERE chat_id=?"+filter+" ORDER BY depth,seq", chat.id)
	if err != nil {
		return nil, errDatabase
	}
	defer rows.Close()
	t := tree{{Row: header}}
	depths := []int{0}
	selected := []sql.NullString{chat.root}
	for rows.Next() {
		var id, role, speaker, text, extra, original string
		var parent, next, reason, speakerID, reported sql.NullString
		var streaming bool
		var at int64
		var depth, hidden int
		if rows.Scan(&id, &parent, &next, &depth, &role, &speaker, &text, &reason, &at, &hidden, &extra, &original, &speakerID, &streaming, &reported) != nil ||
			id == "" || index[id] != 0 || !slices.Contains([]string{"user", "character", "narrator", "system"}, role) {
			return nil, errDatabase
		}
		p := index[parent.String]
		if parent.Valid && p == 0 || depths[p]+1 != depth {
			return nil, errDatabase
		}
		var data, attributes fields
		if json.Unmarshal([]byte(original), &data) != nil || data == nil ||
			json.Unmarshal([]byte(extra), &attributes) != nil || attributes == nil {
			return nil, errDatabase
		}
		if reason.Valid {
			attributes["reasoning"] = encoded(reason.String)
		}
		if role == "user" && speaker != "" && header["user_name"] == nil {
			header["user_name"] = encoded(speaker)
		}
		data["name"] = encoded(speaker)
		data["mes"] = encoded(text)
		data["is_user"] = encoded(role == "user")
		data["is_system"] = encoded(hidden != 0 || role != "system" && string(data["is_system"]) == "true")
		data["extra"] = encoded(attributes)
		if data["send_date"] == nil {
			data["send_date"] = encoded(at)
		}
		// Original rows may describe the entire sibling set from an older
		// JSONL import. The live edges, including duplicate swipes, win.
		for _, key := range []string{"swipes", "swipe_info", "swipe_id"} {
			delete(data, key)
		}
		index[id] = len(t)
		depths = append(depths, depth)
		selected = append(selected, next)
		n := node{Parent: p, Row: data, Swipe: text, Narrator: role == "narrator", System: role == "system"}
		if role == "character" && !streaming {
			n.Usage = legacyUsage(version, chat.id, id, at, attributes["dshgo"], reported.String)
		}
		// A former member's messages keep their identity even after the card is deleted.
		if role == "character" && speakerID.Valid {
			n.SpeakerID = legacyID("card", speakerID.String)
		}
		t = append(t, n)
	}
	if rows.Err() != nil {
		return nil, errDatabase
	}
	for i, next := range selected {
		if !next.Valid {
			continue
		}
		child := index[next.String]
		if child == 0 || t[child].Parent != i {
			return nil, errDatabase
		}
		t[i].Next = child
	}
	leaf := 0
	for t[leaf].Next != 0 {
		leaf = t[leaf].Next
	}
	if chat.leaf.Valid != (leaf != 0) || index[chat.leaf.String] != leaf {
		return nil, errDatabase
	}
	if err := readLegacyStates(ctx, db, chat.id, t, index); err != nil {
		return nil, err
	}
	if chat.hasRuns {
		t[0].Runs, err = readLegacyRuns(ctx, db, chat.id, index)
		if err != nil {
			return nil, err
		}
	}
	if t.bindHeaderVars(leaf) != nil {
		return nil, errDatabase
	}
	return t, nil
}

func (m *migration) stageChat(ctx context.Context, db *sql.DB, chat oldChat, defaults worldDefaults) error {
	card, ok := m.cards[chat.character]
	if !ok {
		return errDatabase
	}
	var meta fields
	var settings legacyWorldSettings
	if json.Unmarshal([]byte(chat.metadata), &meta) != nil || meta == nil || json.Unmarshal([]byte(chat.settings), &settings) != nil {
		return errDatabase
	}
	header := fields{"character_name": encoded(card.name), "chat_metadata": encoded(meta)}
	if user := cmp.Or(settings.UserName, defaults.UserName); user != "" {
		header["user_name"] = encoded(user)
	}
	choice, err := m.promptChoice(chat, settings.legacyPromptSettings, defaults)
	if err != nil {
		return err
	}
	index := map[string]int{}
	t, err := readNodes(ctx, db, m.preview.Version, chat, header, index)
	if err != nil {
		return err
	}
	if m.preview.Version >= 7 {
		if err := readLegacyGroup(ctx, db, chat, &t[0], meta); err != nil {
			return err
		}
	}
	id := legacyID("chat", chat.id)
	base := filepath.Join(card.destination, id)
	if _, err := os.Lstat(base + ".jsonl"); err == nil {
		m.preview.Skipped++
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	t[0].Memories, err = readLegacyMemories(ctx, db, chat.id, m.preview.Version, time.Now().UnixMilli(), index)
	if err != nil {
		return err
	}
	if memory := t[0].Memories; memory != nil {
		m.preview.DirectorMemories += len(memory.Rows) + len(memory.Facts)
	}
	if err := m.loadLegacyConfigs(ctx, db, t, chat, meta); err != nil {
		return err
	}
	if err := m.remapPackRuntime(ctx, t, meta); err != nil {
		return err
	}
	cfg := settings.config(chat.character, defaults.WorldInfo)
	profile, err := m.stageRegex(defaults.Regex.overlay([]byte(chat.settings)), chat.character)
	if err != nil {
		return err
	}
	t[0].Regex = &profile
	t[0].Overrides = settings.overrides(defaults.Overrides)
	t[0].StateDisabled = defaults.StateDisabled
	if settings.StateEnabled != nil {
		t[0].StateDisabled = string(settings.StateEnabled) == "false"
	}
	t[0].WorldConfig = cfg
	if choice != (PromptChoice{}) {
		t[0].Prompts = &choice
	}
	bindings, name := settings.bindings(meta, defaults)
	active := []string{embeddedBook}
	for _, key := range worldSources {
		for _, old := range bindings[key] {
			if book := m.books[old]; book != "" && !slices.Contains(active, book) {
				active = append(active, book)
				origin := worldOrigin{ID: old, Source: key}
				if name != "" && settings.STLorebookIDs[name] == old {
					origin.Name = name
				}
				cfg.Books[book] = origin
			}
		}
	}
	if len(active) > 1 {
		t[0].Books = &active
	}
	t[0].Title = chat.title
	data, err := json.Marshal(t)
	if err != nil {
		return errDatabase
	}
	if err := t.prepareStoryExport(); err != nil {
		return errDatabase
	}
	for _, part := range []struct {
		suffix string
		data   []byte
	}{{".tree", data}, {".jsonl", t.jsonl()}} {
		path := filepath.Join(card.path, id+part.suffix)
		if err := save(path, part.data); err != nil {
			return err
		}
		stamp := time.UnixMilli(chat.at)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			return err
		}
		if card.existing {
			m.moves = append(m.moves, move{path, base + part.suffix})
		}
	}
	m.preview.Chats++
	m.preview.Messages += len(t) - 1
	for _, group := range t.children() {
		m.preview.Alternatives += max(0, len(group)-1)
	}
	return nil
}
