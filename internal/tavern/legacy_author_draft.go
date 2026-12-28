package tavern

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

func (m *migration) stageAuthorDrafts(ctx context.Context, db *sql.DB) error {
	if m.preview.Version < 10 {
		return nil
	}
	var kind string
	err := db.QueryRowContext(ctx, "SELECT type FROM pragma_table_list WHERE schema='main' AND name='authoring_drafts'").Scan(&kind)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil || kind != "table" {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	rows, err := db.QueryContext(ctx, "SELECT id,revision,data_json,updated_at FROM authoring_drafts ORDER BY id")
	if err != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	defer rows.Close()
	for rows.Next() {
		var id, text string
		var draft authorDraftFile
		if rows.Scan(&id, &draft.Revision, &text, &draft.UpdatedAt) != nil || id == "" || draft.Revision < 1 {
			m.preview.SkippedDrafts++
			continue
		}
		old, data, count := legacyAuthorCandidate(text)
		card, found := m.cards[old]
		if !found || data == nil {
			m.preview.SkippedDrafts++
			continue
		}
		draft.Changes, draft.Data = count, data
		draft.Source = sha256.Sum256(encoded([]string{id, text}))
		raw := encoded(draft)
		name := authorDraftID(legacyID("card", old), raw) + ".draft"
		src, dst := filepath.Join(card.path, name), filepath.Join(card.destination, name)
		if card.existing {
			if _, err := os.Lstat(dst); err == nil {
				m.preview.SkippedDrafts++
				continue
			} else if !errors.Is(err, os.ErrNotExist) {
				return errPackStorage
			}
			m.moves = append(m.moves, move{src, dst})
		}
		if err := save(src, raw); err != nil {
			return errPackStorage
		}
		m.preview.Drafts++
	}
	if rows.Err() != nil {
		return cmp.Or(ctx.Err(), errDatabase)
	}
	return nil
}

func authorObject(text string) storyObject {
	raw := []byte(strings.TrimPrefix(text, "\uFEFF"))
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil
	}
	obj, _ := storyJSON(raw).(storyObject)
	return obj
}

// Match the saved character snapshot, never the current card. No authority,
// media paths or unrelated fields are needed to export the declaration.
func legacyAuthorCandidate(text string) (string, json.RawMessage, int) {
	doc := authorObject(text)
	sources, changes := legacyConfigRows(doc["sources"]), legacyConfigRows(doc["changes"])
	if !storyVersionOne(doc["version"]) || len(sources) != 1 || changes == nil || !storyFinite(doc) {
		return "", nil, 0
	}
	s := sources[0]
	target, _ := s["target"].(storyObject)
	id, _ := target["id"].(string)
	if target["kind"] != "character" || id == "" || s["present"] != true || s["origin"] != nil && s["origin"] != "existing" {
		return "", nil, 0
	}
	if token := s["authorityRevision"]; token != nil {
		auth, _ := token.(storyObject)
		domain, _ := auth["domainId"].(string)
		if revision, ok := storyInt(auth["revision"]); !ok || revision < 1 || domain == "" {
			return "", nil, 0
		}
	}
	format, _ := s["sourceFormat"].(string)
	identity, _ := s["identityText"].(string)
	meta := authorObject(identity)
	if _, ok := stateNames(s["mediaRefs"]); !ok || !storyVersionOne(meta["version"]) ||
		!slices.Contains([]string{"json", "png", "charx"}, format) || meta["sourceFormat"] != format ||
		!stateEqual(meta["resources"], s["mediaRefs"]) {
		return "", nil, 0
	}
	raw, _ := s["rawText"].(string)
	base, _ := s["base"].(storyObject)
	_, version := base["spec_version"].(string)
	_, data := base["data"].(storyObject)
	if base["spec"] != "chara_card_v3" || !version || !data || !stateEqual(base, authorObject(raw)) {
		return "", nil, 0
	}
	candidate := applyAuthorChanges(base, "character:"+id, changes)
	own, present := stateLookup(candidate, []string{"data", "extensions", "dshgo"})
	if !present {
		return "", nil, 0
	}
	return id, encoded(storyObject{"extensions": storyObject{"dshgo": own}}), len(changes)
}

// The Flutter export selects all saved changes, in order. Overlapping
// pointers must name the earlier write as a direct or indirect dependency.
func applyAuthorChanges(base storyObject, resource string, changes []storyObject) storyObject {
	type change struct{ path, deps []string }
	prior := map[string]change{}
	for _, row := range changes {
		id, _ := row["id"].(string)
		path, issue := stateTokens(row["path"])
		deps, ok := stateNames(row["dependsOn"])
		if !ok || id == "" || prior[id].path != nil || row["physicalResourceId"] != resource || issue != nil {
			return nil
		}
		closure := map[string]bool{}
		for stack := slices.Clone(deps); len(stack) > 0; {
			key := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if closure[key] {
				continue
			}
			earlier, ok := prior[key]
			if !ok {
				return nil
			}
			closure[key] = true
			stack = append(stack, earlier.deps...)
		}
		for key, earlier := range prior {
			if !closure[key] && (statePrefix(earlier.path, path) || statePrefix(path, earlier.path)) {
				return nil
			}
		}
		prior[id] = change{path, deps}
		switch row["operation"] {
		case "set":
			next, issue := statePut(base, path, row["value"], false)
			if base, _ = next.(storyObject); issue != nil || base == nil {
				return nil
			}
		case "remove":
			if len(path) == 0 || row["value"] != nil {
				return nil
			}
			parent, _ := stateLookup(base, path[:len(path)-1])
			obj, _ := parent.(storyObject)
			key := path[len(path)-1]
			if _, ok := obj[key]; !ok {
				return nil
			}
			delete(obj, key)
		default:
			return nil
		}
	}
	return base
}
