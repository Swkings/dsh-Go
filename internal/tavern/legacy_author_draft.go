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
		var revision int
		var updatedAt int64
		if rows.Scan(&id, &revision, &text, &updatedAt) != nil || id == "" || revision < 1 {
			m.preview.SkippedDrafts++
			continue
		}
		old, draft := legacyAuthorCandidate(text)
		card, found := m.cards[old]
		if !found || draft.Data == nil {
			m.preview.SkippedDrafts++
			continue
		}
		draft.Revision, draft.UpdatedAt = revision, updatedAt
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

// Replay the entire saved revision before selecting exports. The main card
// must be unambiguous; a standalone book draft cannot inherit a live card.
func legacyAuthorCandidate(text string) (string, authorDraftFile) {
	var doc fields
	var sources []json.RawMessage
	var changes []fields
	raw := []byte(strings.TrimPrefix(text, "\uFEFF"))
	if !utf8.Valid(raw) || json.Unmarshal(raw, &doc) != nil || !storyVersionOne(storyJSON(doc["version"])) ||
		json.Unmarshal(doc["sources"], &sources) != nil || json.Unmarshal(doc["changes"], &changes) != nil || changes == nil {
		return "", authorDraftFile{}
	}
	candidates := fields{}
	var card string
	type savedBook struct {
		key    string
		source storyObject
	}
	var books []savedBook
	for _, raw := range sources {
		s, _ := storyJSON(raw).(storyObject)
		target, _ := s["target"].(storyObject)
		id, _ := target["id"].(string)
		kind, _ := target["kind"].(string)
		key := kind + ":" + id
		if id == "" || candidates[key] != nil || !validAuthorSource(s, kind, id) {
			return "", authorDraftFile{}
		}
		var source fields
		json.Unmarshal(raw, &source)
		candidates[key] = source["base"]
		if kind == "character" {
			if card != "" {
				return "", authorDraftFile{}
			}
			card = id
		} else {
			books = append(books, savedBook{key, s})
		}
	}
	if card == "" || !applyAuthorChanges(candidates, changes) {
		return "", authorDraftFile{}
	}
	candidate, _ := storyJSON(candidates["character:"+card]).(storyObject)
	data, _ := candidate["data"].(storyObject)
	ext, _ := data["extensions"].(storyObject)
	if data == nil || data["extensions"] != nil && ext == nil {
		return "", authorDraftFile{}
	}
	draft := authorDraftFile{Changes: len(changes), Data: encoded(storyObject{})}
	if own, present := ext["dshgo"]; present {
		draft.Data = encoded(storyObject{"extensions": storyObject{"dshgo": own}})
	} else if len(books) == 0 {
		return "", authorDraftFile{}
	}
	for _, saved := range books {
		book := authorBookCandidate(saved.source, candidates[saved.key])
		if book == nil {
			return "", authorDraftFile{}
		}
		draft.Books = append(draft.Books, book)
	}
	return card, draft
}

func validAuthorSource(s storyObject, kind, id string) bool {
	if s["present"] != true || s["origin"] != nil && s["origin"] != "existing" {
		return false
	}
	if token := s["authorityRevision"]; token != nil {
		auth, _ := token.(storyObject)
		domain, _ := auth["domainId"].(string)
		if revision, ok := storyInt(auth["revision"]); !ok || revision < 1 || domain == "" {
			return false
		}
	}
	format, _ := s["sourceFormat"].(string)
	raw, _ := s["rawText"].(string)
	base, _ := s["base"].(storyObject)
	media, ok := stateNames(s["mediaRefs"])
	if !ok || base == nil || !storyFinite(base) || !stateEqual(base, authorObject(raw)) {
		return false
	}
	switch kind {
	case "lorebook":
		return len(media) == 0 && authorBookName.MatchString(id) && validAuthorBook(base, format)
	case "character":
		identity, _ := s["identityText"].(string)
		meta := authorObject(identity)
		_, version := base["spec_version"].(string)
		_, data := base["data"].(storyObject)
		return storyVersionOne(meta["version"]) && slices.Contains([]string{"json", "png", "charx"}, format) &&
			meta["sourceFormat"] == format && stateEqual(meta["resources"], s["mediaRefs"]) &&
			base["spec"] == "chara_card_v3" && version && data
	}
	return false
}

// Dependencies may cross resources. Only writes within the same resource
// need a direct or indirect dependency when their paths overlap.
func applyAuthorChanges(candidates fields, changes []fields) bool {
	type change struct {
		resource   string
		path, deps []string
	}
	prior := map[string]change{}
	for _, row := range changes {
		id, _ := storyJSON(row["id"]).(string)
		resource, _ := storyJSON(row["physicalResourceId"]).(string)
		path, issue := stateTokens(storyJSON(row["path"]))
		deps, ok := stateNames(storyJSON(row["dependsOn"]))
		if !ok || id == "" || prior[id].path != nil || candidates[resource] == nil || issue != nil {
			return false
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
				return false
			}
			closure[key] = true
			stack = append(stack, earlier.deps...)
		}
		for key, earlier := range prior {
			if earlier.resource == resource && !closure[key] && (statePrefix(earlier.path, path) || statePrefix(path, earlier.path)) {
				return false
			}
		}
		prior[id] = change{resource, path, deps}
		value := row["value"]
		switch storyJSON(row["operation"]) {
		case "set":
			if value == nil {
				value = json.RawMessage("null")
			}
			if !storyFinite(storyJSON(value)) {
				return false
			}
		case "remove":
			if len(path) == 0 || storyJSON(value) != nil {
				return false
			}
			value = nil
		default:
			return false
		}
		next := authorJSONChange(candidates[resource], path, value)
		if len(next) == 0 || next[0] != '{' {
			return false
		}
		candidates[resource] = next
	}
	return true
}
